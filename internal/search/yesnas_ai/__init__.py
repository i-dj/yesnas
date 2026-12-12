"""YesNAS recognition service: face recognition, semantic search (CLIP) and text recognition (OCR), served to the backend over HTTP."""

import os

# Version: written into an environment variable when the Docker image is built (same version as the album app); dev when running Python directly
__version__ = os.environ.get("YESNAS_AI_VERSION", "dev")
