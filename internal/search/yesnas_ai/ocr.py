"""Text recognition: reads the text in photos (IDs, documents, screenshots, signs...) and stores it in the database so photos can be searched by text.

Runs Baidu PaddlePaddle PP-OCRv6 (Apache-2.0) through RapidOCR: it reads Chinese and English, and upside-down text too (orientation classification). The models are ONNX,
run on onnxruntime like the face models, and take 300 to 400 ms on the CPU for a 1440-pixel preview; the model files are installed with the rapidocr package, so no separate download is needed.
"""

from __future__ import annotations

import logging
import threading

import numpy as np

log = logging.getLogger(__name__)

MODEL_ID = "pp-ocrv6-small"
MIN_SCORE = 0.6  # Drop lines with confidence below this; they are mostly patterns or leaves misread as text


class OcrModel:
    def __init__(self):
        from rapidocr import RapidOCR

        from .runtime import threads

        n = threads()
        self.engine = RapidOCR(
            params={
                "EngineConfig.onnxruntime.intra_op_num_threads": n,
                "EngineConfig.onnxruntime.inter_op_num_threads": 1,
            }
        )
        self.lock = threading.Lock()
        log.info("text recognition model %s loaded", MODEL_ID)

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
