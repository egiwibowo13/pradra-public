# AIForge training runtime image.
#
# Two stages on purpose. The build toolchain (build-essential) and the Python
# packaging tooling (pip/setuptools/wheel) exist only in the builder; the
# shipped stage carries the virtualenv plus the two runtime libs it needs.
# pip vendors msgpack and the base image ships setuptools, and both are
# recurring HIGH findings in the Trivy gate even though neither is used at
# serve time — so neither is present in the final stage at all.

FROM python:3.12-slim AS builder

ENV PIP_NO_CACHE_DIR=1

# Build deps in case a dependency has no wheel for the target arch
# (the image is built for amd64 + arm64).
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential && rm -rf /var/lib/apt/lists/*

WORKDIR /src
COPY pyproject.toml ./
COPY aiforge_runtime ./aiforge_runtime

RUN python -m venv /opt/venv \
    && /opt/venv/bin/pip install --upgrade pip setuptools wheel \
    && /opt/venv/bin/pip install . \
    && /opt/venv/bin/pip uninstall -y setuptools wheel \
    && /opt/venv/bin/pip uninstall -y pip \
    && find /opt/venv -name '__pycache__' -type d -prune -exec rm -rf {} +

# ---------------------------------------------------------------------------

FROM python:3.12-slim

ENV PYTHONUNBUFFERED=1 \
    PATH=/opt/venv/bin:$PATH \
    AIFORGE_RUNTIME_LOG_LEVEL=INFO

# curl for the healthcheck, libgomp1 for the OpenMP runtime scikit-learn (and
# the optional LightGBM/XGBoost extra) links against.
RUN apt-get update && apt-get install -y --no-install-recommends \
    curl libgomp1 && rm -rf /var/lib/apt/lists/* \
    && rm -rf /usr/local/lib/python3.12/site-packages/pip* \
    /usr/local/lib/python3.12/site-packages/setuptools* \
    /usr/local/lib/python3.12/site-packages/wheel* \
    /usr/local/lib/python3.12/site-packages/pkg_resources \
    /usr/local/lib/python3.12/ensurepip \
    /usr/local/bin/pip /usr/local/bin/pip3 /usr/local/bin/pip3.12

COPY --from=builder /opt/venv /opt/venv

WORKDIR /app

EXPOSE 9002
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=5 \
    CMD curl -fsS http://localhost:9002/healthz || exit 1

CMD ["uvicorn", "aiforge_runtime.app:app", "--host", "0.0.0.0", "--port", "9002"]
