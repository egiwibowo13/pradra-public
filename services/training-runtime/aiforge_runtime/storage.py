"""S3-compatible object storage helpers for the training runtime.

Uses boto3 against any S3-compatible endpoint (MinIO for local dev). Keeps a
thin surface: get a CSV object as bytes and put an artifact object.
"""

from __future__ import annotations

from dataclasses import dataclass
from typing import Optional

import boto3
from botocore.client import Config
from botocore.exceptions import ClientError


@dataclass
class StorageConfig:
    endpoint: str
    access_key: str
    secret_key: str
    bucket: str
    region: str = "us-east-1"

    @classmethod
    def from_dict(cls, d: dict) -> "StorageConfig":
        return cls(
            endpoint=d.get("endpoint", ""),
            access_key=d.get("access_key", ""),
            secret_key=d.get("secret_key", ""),
            bucket=d["bucket"],
            region=d.get("region", "us-east-1"),
        )


def _client(cfg: StorageConfig):
    return boto3.client(
        "s3",
        endpoint_url=cfg.endpoint or None,
        aws_access_key_id=cfg.access_key or None,
        aws_secret_access_key=cfg.secret_key or None,
        region_name=cfg.region,
        config=Config(signature_version="s3v4", s3={"addressing_style": "path"}),
    )


def get_object(cfg: StorageConfig, key: str) -> bytes:
    client = _client(cfg)
    obj = client.get_object(Bucket=cfg.bucket, Key=key)
    return obj["Body"].read()


def put_object(
    cfg: StorageConfig,
    key: str,
    data: bytes,
    content_type: str = "application/octet-stream",
) -> None:
    client = _client(cfg)
    client.put_object(Bucket=cfg.bucket, Key=key, Body=data, ContentType=content_type)


def object_exists(cfg: StorageConfig, key: str) -> bool:
    client = _client(cfg)
    try:
        client.head_object(Bucket=cfg.bucket, Key=key)
        return True
    except ClientError:
        return False


__all__ = ["StorageConfig", "get_object", "put_object", "object_exists"]
