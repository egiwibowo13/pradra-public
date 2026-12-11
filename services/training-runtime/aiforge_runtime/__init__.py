"""AIForge training runtime.

A stateless HTTP service invoked by the Go control plane's training worker to
execute a single training job: load the materialized feature CSV from object
storage, train a model, persist the artifact back to storage, and report
metrics. See plans/P-041-python-training-runtime.md.
"""

__version__ = "0.1.0"
