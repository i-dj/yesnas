"""Text recognition: reads the text in photos (IDs, documents, screenshots, signs...) and stores it in the database so photos can be searched by text.

Runs Baidu PaddlePaddle PP-OCRv6 (Apache-2.0) through RapidOCR: it reads Chinese and English, and upside-down text too (orientation classification). The models are ONNX,
run on onnxruntime like the face models, and take 300 to 400 ms on the CPU for a 1440-pixel preview; the model files are installed with the rapidocr package, so no separate download is needed.
"""

from __future__ import annotations

import logging
import threading
from pathlib import Path

import numpy as np

log = logging.getLogger(__name__)

MODEL_ID = "pp-ocrv6-small"
MIN_SCORE = 0.6  # Drop lines with confidence below this; they are mostly patterns or leaves misread as text


class OcrModel:
    def __init__(self):
        from rapidocr import RapidOCR

        from .runtime import providers, threads

        n = threads()
        self.engine = RapidOCR(
            params={
                "EngineConfig.onnxruntime.intra_op_num_threads": n,
                "EngineConfig.onnxruntime.inter_op_num_threads": 1,
            }
        )
        if providers()[0] == "OpenVINOExecutionProvider":
            self._find_on_gpu()
        self.lock = threading.Lock()
        log.info("text recognition model %s loaded", MODEL_ID)

    def _find_on_gpu(self) -> None:
        """Finding where the text is takes most of the time, and an Intel GPU does it several times faster. Reading it and telling
        which way up it is stay on the CPU: their input sizes keep changing, and the GPU compiles anew for each."""
        from .runtime import onnx_session

        try:
            # rapidocr loads a model on first use and has no setting for OpenVINO, so load it now and give it our session
            det = self.engine._load_det_model()
            det.session.session = onnx_session(Path(det.session.session._model_path))
            log.info("text finding runs on %s", det.session.session.get_providers()[0])
        except Exception as e:  # noqa: BLE001 —— another version of rapidocr may be built differently; the CPU still works
            log.warning("text finding stays on the CPU: %s", e)

    def read(self, bgr: np.ndarray) -> dict:
        """Read the text in the image: text is the full text ordered top to bottom and left to right, one line per line break; lines carries the confidence of each line"""
        with self.lock:
            result = self.engine(bgr)
        lines = []
        for text, score in zip(result.txts or (), result.scores or (), strict=True):
            text = text.strip()
            if text and score >= MIN_SCORE:
                lines.append({"text": text, "score": round(float(score), 3)})
        return {"text": "\n".join(line["text"] for line in lines), "lines": lines}
