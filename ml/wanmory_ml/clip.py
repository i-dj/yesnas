"""Semantic search: Chinese-CLIP (Alibaba DAMO Academy OFA-Sys, MIT license) puts images and Chinese text in the same vector space,
so the text vector for "sunset at the beach" is close to the image vectors of beach sunset photos. Image vectors are stored, and a search computes the text vector to compare against them.

Chinese-CLIP has no ready-made ONNX, so this runs on PyTorch + transformers: MPS (GPU) on Apple silicon, CUDA with an NVIDIA GPU,
and the CPU otherwise. Vectors are normalized to length 1, so the dot product of two vectors is their cosine similarity.
"""

from __future__ import annotations

import logging
import threading

import cv2
import numpy as np
import torch
from PIL import Image
from transformers import ChineseCLIPModel, ChineseCLIPProcessor

from .models import CLIP_REPOS, hf_model

log = logging.getLogger(__name__)


def gpu_device() -> str | None:
    """The GPU PyTorch can use on this machine: cuda for NVIDIA, mps for Apple silicon, None if there is none"""
    if torch.cuda.is_available():
        return "cuda"
    if torch.backends.mps.is_available():
        return "mps"
    return None


def device() -> str:
    """The one to use now: cpu when the settings say CPU only (see runtime.py)"""
    from .runtime import cpu_only

    if cpu_only():
        return "cpu"
    if torch.cuda.is_available():
        return "cuda"
    if torch.backends.mps.is_available():
        return "mps"
    return "cpu"


class ClipModel:
    def __init__(self, name: str):
        if name not in CLIP_REPOS:
            raise ValueError(f"Unknown CLIP model: {name}")
        path = hf_model(name, CLIP_REPOS[name])
        self.name = name
        self.device = device()
        # Use half precision on a GPU: the ViT-H/14 weights drop from 4.1 GB to 1.9 GB, and the vectors have cosine similarity 0.99999 with full precision,
        # so stored vectors need no recomputing. On the CPU half precision is slow and not always supported, so use full precision
        self.dtype = torch.float16 if self.device in ("mps", "cuda") else torch.float32
        self.model = ChineseCLIPModel.from_pretrained(path, dtype=self.dtype).to(self.device).eval()
        self.processor = ChineseCLIPProcessor.from_pretrained(path)
        self.dim = self.model.config.projection_dim
        # Let only one request use the model at a time: concurrent inference fails on MPS and would not be faster anyway
        self.lock = threading.Lock()
        log.info("CLIP model %s loaded (%s, %d dims)", name, self.device, self.dim)

    @torch.inference_mode()
    def image(self, bgr: np.ndarray) -> list[float]:
        """Vector of one image (OpenCV BGR)"""
        pil = Image.fromarray(cv2.cvtColor(bgr, cv2.COLOR_BGR2RGB))
        # Convert the pixels to the model precision too (BatchFeature.to only converts floating point)
        inputs = self.processor(images=pil, return_tensors="pt").to(self.device).to(self.dtype)
        with self.lock:
            out = self.model.get_image_features(**inputs)
        return _normalize(out)[0]

    @torch.inference_mode()
    def texts(self, texts: list[str]) -> list[list[float]]:
        """Vectors of several texts, in the same order as texts"""
        inputs = self.processor(text=texts, padding=True, truncation=True, max_length=52, return_tensors="pt").to(
            self.device
        )
        with self.lock:
            out = self.model.get_text_features(**inputs)
        return _normalize(out)


def _normalize(t) -> list[list[float]]:
    # Newer transformers may return an object with pooler_output; older versions return the tensor directly
    if not isinstance(t, torch.Tensor):
        pooled = getattr(t, "pooler_output", None)
        t = pooled if pooled is not None else t[0]
    t = torch.nn.functional.normalize(t.float(), dim=-1)
    return t.cpu().numpy().tolist()
