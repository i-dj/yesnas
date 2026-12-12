"""Start the AI service: python -m wanmory_ml (or uv run python -m wanmory_ml).

WANMORY_ML_HOST and WANMORY_ML_PORT change the listen address; the default is 0.0.0.0:3003.
With WANMORY_FACE_MODEL_PRELOAD=1 the face model is loaded at startup (downloaded first the first time) instead of waiting for the first request; the CLIP model is several GB,
so it loads in the background, and face recognition keeps working while it loads.
"""

import logging
import os
import threading

import uvicorn

from . import models
from .app import DEFAULT_CLIP_MODEL, DEFAULT_FACE_MODEL, app, clip_model, face_model


def main() -> None:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s: %(message)s")
    # Models downloaded earlier are owned by root; hand them to the owner of the model directory (so the user on the host can delete them)
    threading.Thread(target=models.give_to_owner, daemon=True).start()
    if os.environ.get("WANMORY_FACE_MODEL_PRELOAD") == "1":
        face_model(DEFAULT_FACE_MODEL)
        threading.Thread(target=clip_model, args=(DEFAULT_CLIP_MODEL,), daemon=True).start()
    uvicorn.run(
        app,
        host=os.environ.get("WANMORY_ML_HOST", "0.0.0.0"),
        port=int(os.environ.get("WANMORY_ML_PORT", "3003")),
        log_level="info",
    )


main()
