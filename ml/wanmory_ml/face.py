"""Face detection (SCRFD) and face features (ArcFace), run with ONNX Runtime.

Flow: the whole image is resized to 640×640 (keeping the aspect ratio, black padding at the bottom right) → SCRFD finds face boxes and 5 landmarks (two eyes, nose tip, two mouth corners)
→ each face is aligned by its landmarks and cropped to 112×112 → ArcFace computes a 512-dimensional feature (normalized to length 1, so the dot product of two faces is their cosine similarity).
Two quality metrics are also computed for each face, which the backend uses to decide whether the face can be used for grouping:
  blur: Laplacian variance of the aligned face; the smaller, the blurrier;
  yaw: how far the head is turned left or right, the distance of the nose tip from the midpoint of the eyes divided by the eye distance; 0 is frontal, and around 0.5 is already a strong side view.
The SCRFD output decoding and NMS follow the InsightFace (MIT license) implementation.
"""

from __future__ import annotations

import logging
from dataclasses import dataclass

import cv2
import numpy as np

from .models import insightface_pack
from .runtime import onnx_session

log = logging.getLogger(__name__)

# Standard positions of the 5 landmarks in the 112×112 image used when training ArcFace; alignment transforms the detected landmarks to here
ARCFACE_TEMPLATE = np.array(
    [[38.2946, 51.6963], [73.5318, 51.5014], [56.0252, 71.7366], [41.5493, 92.3655], [70.7299, 92.2041]],
    dtype=np.float32,
)

DET_SIZE = 640
NMS_THRESHOLD = 0.4


@dataclass
class Face:
    box: list[float]  # x, y, w, h, in original image pixels
    score: float
    landmarks: list[list[float]]  # 5 points, in original image pixels
    embedding: list[float]  # 512 dimensions, length 1
    blur: float
    yaw: float


class FaceModel:
    """The detection and feature models in one model pack (for example antelopev2)."""

    def __init__(self, pack: str):
        self.pack = pack
        directory = insightface_pack(pack)
        det = next(p for p in directory.glob("*.onnx") if p.name.startswith(("scrfd", "det_")))
        rec = next(p for p in directory.glob("*.onnx") if p.name.startswith(("glint", "w600k")))
        self.det = onnx_session(det)
        self.rec = onnx_session(rec)
        self.det_input = self.det.get_inputs()[0].name
        self.rec_input = self.rec.get_inputs()[0].name
        self.det_outputs = [o.name for o in self.det.get_outputs()]
        self.dim = self.rec.get_outputs()[0].shape[-1]
        # SCRFD-10G with landmarks: 3 scales (strides 8, 16, 32), 2 anchors per position, 9 outputs: scores×3, boxes×3, landmarks×3
        self.fmc = 3
        self.strides = [8, 16, 32]
        self.anchors = 2
        self._centers: dict[tuple[int, int, int], np.ndarray] = {}
        log.info(
            "face model %s loaded: detection %s, embedding %s (%d dims), providers %s",
            pack,
            det.name,
            rec.name,
            self.dim,
            self.det.get_providers(),
        )

    def analyze(self, image: np.ndarray, min_score: float = 0.5) -> list[Face]:
        boxes, kpss = self._detect(image, min_score)
        faces = []
        for box, kps in zip(boxes, kpss, strict=True):
            aligned = _align(image, kps)
            faces.append(
                Face(
                    box=[float(box[0]), float(box[1]), float(box[2] - box[0]), float(box[3] - box[1])],
                    score=float(box[4]),
                    landmarks=kps.round(2).tolist(),
                    embedding=self._embed(aligned).tolist(),
                    blur=float(cv2.Laplacian(cv2.cvtColor(aligned, cv2.COLOR_BGR2GRAY), cv2.CV_64F).var()),
                    yaw=_yaw(kps),
                )
            )
        return faces

    def _detect(self, image: np.ndarray, threshold: float):
        h, w = image.shape[:2]
        scale = DET_SIZE / max(h, w)
        resized = cv2.resize(image, (round(w * scale), round(h * scale)))
        canvas = np.zeros((DET_SIZE, DET_SIZE, 3), dtype=np.uint8)
        canvas[: resized.shape[0], : resized.shape[1]] = resized
        blob = cv2.dnn.blobFromImage(canvas, 1 / 128, (DET_SIZE, DET_SIZE), (127.5, 127.5, 127.5), swapRB=True)
        outs = self.det.run(self.det_outputs, {self.det_input: blob})
        if outs[0].ndim == 3:  # some exports include a batch dimension
            outs = [o[0] for o in outs]

        scores_all, boxes_all, kps_all = [], [], []
        for i, stride in enumerate(self.strides):
            scores = outs[i].reshape(-1)
            bbox = outs[i + self.fmc] * stride
            kps = outs[i + self.fmc * 2] * stride
            centers = self._anchor_centers(DET_SIZE // stride, DET_SIZE // stride, stride)
            keep = np.where(scores >= threshold)[0]
            if len(keep) == 0:
                continue
            c = centers[keep]
            b = bbox[keep]
            boxes_all.append(np.stack([c[:, 0] - b[:, 0], c[:, 1] - b[:, 1], c[:, 0] + b[:, 2], c[:, 1] + b[:, 3]], -1))
            k = kps[keep].reshape(-1, 5, 2)
            kps_all.append(k + c[:, None, :])
            scores_all.append(scores[keep])
        if not scores_all:
            return np.zeros((0, 5)), np.zeros((0, 5, 2))

        scores = np.concatenate(scores_all)
        boxes = np.concatenate(boxes_all) / scale
        kpss = np.concatenate(kps_all) / scale
        dets = np.hstack([boxes, scores[:, None]]).astype(np.float32)
        order = scores.argsort()[::-1]
        dets, kpss = dets[order], kpss[order]
        keep = _nms(dets, NMS_THRESHOLD)
        dets, kpss = dets[keep], kpss[keep]
        # keep the box within the image
        dets[:, [0, 2]] = dets[:, [0, 2]].clip(0, w)
        dets[:, [1, 3]] = dets[:, [1, 3]].clip(0, h)
        return dets, kpss

    def _anchor_centers(self, height: int, width: int, stride: int) -> np.ndarray:
        key = (height, width, stride)
        if key not in self._centers:
            grid = np.stack(np.mgrid[:height, :width][::-1], axis=-1).astype(np.float32)
            centers = (grid * stride).reshape(-1, 2)
            self._centers[key] = np.repeat(centers, self.anchors, axis=0)
        return self._centers[key]

    def _embed(self, aligned: np.ndarray) -> np.ndarray:
        blob = cv2.dnn.blobFromImage(aligned, 1 / 127.5, (112, 112), (127.5, 127.5, 127.5), swapRB=True)
        v = self.rec.run(None, {self.rec_input: blob})[0][0]
        return (v / np.linalg.norm(v)).astype(np.float32)


def _align(image: np.ndarray, kps: np.ndarray) -> np.ndarray:
    m, _ = cv2.estimateAffinePartial2D(kps.astype(np.float32), ARCFACE_TEMPLATE, method=cv2.LMEDS)
    return cv2.warpAffine(image, m, (112, 112), borderValue=0.0)


def _yaw(kps: np.ndarray) -> float:
    left_eye, right_eye, nose = kps[0], kps[1], kps[2]
    mid = (left_eye + right_eye) / 2
    span = float(np.linalg.norm(right_eye - left_eye)) or 1.0
    return round(float(nose[0] - mid[0]) / span, 3)


def _nms(dets: np.ndarray, threshold: float) -> list[int]:
    x1, y1, x2, y2, scores = dets.T
    areas = (x2 - x1 + 1) * (y2 - y1 + 1)
    order = scores.argsort()[::-1]
    keep = []
    while order.size > 0:
        i = order[0]
        keep.append(int(i))
        xx1 = np.maximum(x1[i], x1[order[1:]])
        yy1 = np.maximum(y1[i], y1[order[1:]])
        xx2 = np.minimum(x2[i], x2[order[1:]])
        yy2 = np.minimum(y2[i], y2[order[1:]])
        inter = np.maximum(0.0, xx2 - xx1 + 1) * np.maximum(0.0, yy2 - yy1 + 1)
        iou = inter / (areas[i] + areas[order[1:]] - inter)
        order = order[np.where(iou <= threshold)[0] + 1]
    return keep
