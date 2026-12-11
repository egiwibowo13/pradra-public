"""FastAPI app exposing the training runtime contract to the Go control plane.

Endpoints:
  GET  /healthz        — liveness
  POST /train          — execute one training job
  POST /evaluate       — evaluate a trained artifact on a held-out split
  POST /predict        — real-time inference from a contract input map
  POST /predict-batch  — score a chunk of rows for a batch job (P-081)

The /train request is the wire contract between the Go worker (P-040) and the
Python runtime (P-041). On success it returns metrics + the object-storage key
of the serialized model artifact; on failure it returns a 400 with an error
detail so the Go worker marks the job failed.
"""

from __future__ import annotations

import logging
import os
import uuid
from typing import Any, Dict, List, Optional

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from . import algorithms, storage
from .evaluator import evaluate
from .predictor import predict, predict_batch
from .trainer import train
from .transforms import parse_time

log = logging.getLogger("aiforge.runtime")
logging.basicConfig(
    level=os.environ.get("AIFORGE_RUNTIME_LOG_LEVEL", "INFO"),
    format='{"ts":"%(asctime)s","level":"%(levelname)s","logger":"%(name)s","msg":%(message)s}',
)

app = FastAPI(title="AIForge Training Runtime", version="0.1.0")


class StorageConfigModel(BaseModel):
    endpoint: str = ""
    access_key: str = ""
    secret_key: str = ""
    bucket: str
    region: str = "us-east-1"


class TrainRequest(BaseModel):
    job_id: str
    workspace_id: str
    algorithm: str
    problem_type: str = ""
    target_column: str = ""
    hyperparams: Dict[str, Any] = Field(default_factory=dict)
    source_key: str  # object-storage key of the materialized feature CSV
    artifact_key: str  # object-storage key where the model artifact is written
    storage: StorageConfigModel
    # Compiled derived-feature program (P-088), embedded in the artifact so the
    # serving path recomputes the same columns. Empty for feature sets without
    # transforms.
    transforms: Dict[str, Any] = Field(default_factory=dict)


class TrainResponse(BaseModel):
    job_id: str
    metrics: Dict[str, Any]
    artifact_key: str


class EvaluateRequest(BaseModel):
    evaluation_id: str
    workspace_id: str
    problem_type: str = ""
    target_column: str = ""
    source_key: str  # object-storage key of the materialized feature CSV
    artifact_key: str  # object-storage key of the trained model artifact
    split: Dict[str, Any] = Field(default_factory=dict)
    storage: StorageConfigModel


class EvaluateResponse(BaseModel):
    evaluation_id: str
    report: Dict[str, Any]


class PredictRequest(BaseModel):
    artifact_key: str  # object-storage key of the trained model artifact
    inputs: Dict[str, Any] = Field(default_factory=dict)
    storage: StorageConfigModel


class PredictResponse(BaseModel):
    prediction: Any = None
    probabilities: Optional[Dict[str, float]] = None


class PredictBatchRequest(BaseModel):
    artifact_key: str  # object-storage key of the trained model artifact
    rows: List[Dict[str, Any]] = Field(default_factory=list)
    storage: StorageConfigModel
    # Frozen at batch job submit by the control plane (P-081) so derived
    # features resolve identically for every row of the job. Absent means "now",
    # matching the real-time path.
    reference_time: Optional[str] = None


class PredictBatchRow(BaseModel):
    prediction: Any = None
    probabilities: Optional[Dict[str, float]] = None
    # Set when this row alone could not be scored; the rest of the chunk still
    # returns predictions.
    error: Optional[str] = None


class PredictBatchResponse(BaseModel):
    rows: List[PredictBatchRow] = Field(default_factory=list)


@app.get("/healthz")
def healthz():
    return {"status": "ok"}


@app.get("/algorithms")
def list_algorithms(problem_type: Optional[str] = None):
    if problem_type:
        return {"algorithms": algorithms.supported_for(problem_type)}
    return {"algorithms": algorithms.algorithms()}


@app.post("/train", response_model=TrainResponse)
def train_endpoint(req: TrainRequest):
    correlation = req.job_id or str(uuid.uuid4())
    log.info(
        "training job %s: algo=%s problem=%s",
        correlation,
        req.algorithm,
        req.problem_type,
    )
    try:
        cfg = storage.StorageConfig.from_dict(req.storage.model_dump())
        csv_bytes = storage.get_object(cfg, req.source_key)
        result = train(
            csv_bytes=csv_bytes,
            algorithm=req.algorithm,
            problem_type=req.problem_type,
            target_column=req.target_column,
            hyperparams=req.hyperparams or None,
            transforms=req.transforms or None,
        )
        storage.put_object(cfg, req.artifact_key, result.artifact)
        log.info(
            "training job %s done: %s artifact=%s",
            correlation,
            result.metrics,
            req.artifact_key,
        )
        return TrainResponse(
            job_id=req.job_id, metrics=result.metrics, artifact_key=req.artifact_key
        )
    except Exception as exc:  # noqa: BLE001 — surface any failure to the worker
        log.error("training job %s failed: %s", correlation, exc)
        raise HTTPException(status_code=400, detail=str(exc))


@app.post("/evaluate", response_model=EvaluateResponse)
def evaluate_endpoint(req: EvaluateRequest):
    correlation = req.evaluation_id or str(uuid.uuid4())
    log.info(
        "evaluation %s: problem=%s source=%s artifact=%s",
        correlation,
        req.problem_type,
        req.source_key,
        req.artifact_key,
    )
    try:
        cfg = storage.StorageConfig.from_dict(req.storage.model_dump())
        csv_bytes = storage.get_object(cfg, req.source_key)
        artifact_bytes = storage.get_object(cfg, req.artifact_key)
        report = evaluate(
            csv_bytes=csv_bytes,
            artifact_bytes=artifact_bytes,
            problem_type=req.problem_type,
            target_column=req.target_column,
            split=req.split or None,
        )
        log.info("evaluation %s done: %s", correlation, report.get("metrics"))
        return EvaluateResponse(evaluation_id=req.evaluation_id, report=report)
    except Exception as exc:  # noqa: BLE001 — surface any failure to the control plane
        log.error("evaluation %s failed: %s", correlation, exc)
        raise HTTPException(status_code=400, detail=str(exc))


@app.post("/predict", response_model=PredictResponse)
def predict_endpoint(req: PredictRequest):
    try:
        cfg = storage.StorageConfig.from_dict(req.storage.model_dump())
        artifact_bytes = storage.get_object(cfg, req.artifact_key)
        result = predict(artifact_bytes, req.inputs, cache_key=req.artifact_key)
        return PredictResponse(
            prediction=result.get("prediction"),
            probabilities=result.get("probabilities"),
        )
    except Exception as exc:  # noqa: BLE001 — surface any failure to the control plane
        log.error("prediction failed for artifact %s: %s", req.artifact_key, exc)
        raise HTTPException(status_code=400, detail=str(exc))


@app.post("/predict-batch", response_model=PredictBatchResponse)
def predict_batch_endpoint(req: PredictBatchRequest):
    try:
        cfg = storage.StorageConfig.from_dict(req.storage.model_dump())
        artifact_bytes = storage.get_object(cfg, req.artifact_key)
        ref_time = parse_time(req.reference_time) if req.reference_time else None
        results = predict_batch(
            artifact_bytes,
            req.rows,
            cache_key=req.artifact_key,
            reference_time=ref_time,
        )
        return PredictBatchResponse(rows=[PredictBatchRow(**r) for r in results])
    except Exception as exc:  # noqa: BLE001 — surface any failure to the control plane
        log.error(
            "batch prediction failed for artifact %s (%d rows): %s",
            req.artifact_key,
            len(req.rows),
            exc,
        )
        raise HTTPException(status_code=400, detail=str(exc))


__all__ = ["app"]
