FROM python:3.12-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 U2NET_HOME=/opt/models OMP_NUM_THREADS=2
RUN pip install --no-cache-dir "rembg[cpu]==2.0.69"
RUN python -c "from rembg import new_session; new_session('u2net_human_seg', providers=['CPUExecutionProvider'])"
RUN python -c "from rembg import new_session; new_session('isnet-general-use', providers=['CPUExecutionProvider'])"
RUN pip install --no-cache-dir "mediapipe==0.10.21" "opencv-contrib-python==4.11.0.86" "opencv-python-headless==4.11.0.86"
RUN apt-get update && apt-get install -y --no-install-recommends libgl1 libglib2.0-0 && rm -rf /var/lib/apt/lists/*
RUN python -c "import urllib.request; urllib.request.urlretrieve('https://storage.googleapis.com/mediapipe-models/face_landmarker/face_landmarker/float16/1/face_landmarker.task', '/opt/models/face_landmarker.task')"
# MediaPipe 0.10 uses NumPy 1.x; keep the TIFF reader compatible as well.
RUN pip install --no-cache-dir "tifffile==2024.9.20" && pip check
WORKDIR /app
RUN python -c "import urllib.request; urllib.request.urlretrieve('https://storage.googleapis.com/mediapipe-models/pose_landmarker/pose_landmarker_full/float16/1/pose_landmarker_full.task', '/opt/models/pose_landmarker_full.task')"
RUN chmod -R a+rX /opt/models
RUN python -c "from rembg import new_session; new_session('u2net_cloth_seg', providers=['CPUExecutionProvider'])" && chmod -R a+rX /opt/models
COPY server.py /app/server.py
COPY face_guard.py /app/face_guard.py
COPY body_guard.py /app/body_guard.py
COPY matte.py /app/matte.py
COPY garment_guard.py /app/garment_guard.py
ENV NUMBA_CACHE_DIR=/tmp/numba XDG_CACHE_HOME=/tmp/cache HOME=/tmp
USER 65534:65534
EXPOSE 7000
CMD ["python", "server.py"]
