FROM python:3.12-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 U2NET_HOME=/opt/models OMP_NUM_THREADS=2
RUN pip install --no-cache-dir "rembg[cpu]==2.0.69"
RUN python -c "from rembg import new_session; new_session('u2net_human_seg', providers=['CPUExecutionProvider'])"
RUN python -c "from rembg import new_session; new_session('isnet-general-use', providers=['CPUExecutionProvider'])"
RUN pip install --no-cache-dir "mediapipe==0.10.21" "opencv-contrib-python==4.11.0.86" "opencv-python-headless==4.11.0.86"
RUN apt-get update && apt-get install -y --no-install-recommends libgl1 libglib2.0-0 && rm -rf /var/lib/apt/lists/*
RUN python -c "import urllib.request,hashlib,pathlib; p=pathlib.Path('/opt/models/face_landmarker.task'); urllib.request.urlretrieve('https://storage.googleapis.com/mediapipe-models/face_landmarker/face_landmarker/float16/1/face_landmarker.task',p); assert hashlib.sha256(p.read_bytes()).hexdigest()=='64184e229b263107bc2b804c6625db1341ff2bb731874b0bcc2fe6544e0bc9ff','face model checksum mismatch'"
# MediaPipe 0.10 uses NumPy 1.x; keep the TIFF reader compatible as well.
RUN pip install --no-cache-dir "tifffile==2024.9.20" && pip check
WORKDIR /app
RUN python -c "import urllib.request; urllib.request.urlretrieve('https://storage.googleapis.com/mediapipe-models/pose_landmarker/pose_landmarker_full/float16/1/pose_landmarker_full.task', '/opt/models/pose_landmarker_full.task')"
RUN chmod -R a+rX /opt/models
RUN python -c "from rembg import new_session; new_session('u2net_cloth_seg', providers=['CPUExecutionProvider'])" && chmod -R a+rX /opt/models
RUN python -c "import urllib.request,hashlib,pathlib; p=pathlib.Path('/opt/models/pose_landmarker_heavy.task'); urllib.request.urlretrieve('https://huggingface.co/litert-community/MediaPipe-PoseLandmarker-Heavy/resolve/main/pose_landmarker_heavy.task?download=true',p); assert hashlib.sha256(p.read_bytes()).hexdigest()=='64437af838a65d18e5ba7a0d39b465540069bc8aae8308de3e318aad31fcbc7b','pose model checksum mismatch'; p.chmod(0o644)"
ENV POSE_MODEL=/opt/models/pose_landmarker_heavy.task
RUN python -c "import urllib.request,hashlib,pathlib,zipfile,io; data=urllib.request.urlopen('https://download.openmmlab.com/mmpose/v1/projects/rtmposev1/onnx_sdk/rtmpose-l_simcc-body7_pt-body7_420e-384x288-3f5a1437_20230504.zip').read(); assert hashlib.sha256(data).hexdigest()=='fed40dcfafdbadaebaa9681569f6594220313bd90f29d8ff039256076745f349','pose archive checksum mismatch'; z=zipfile.ZipFile(io.BytesIO(data)); names=[n for n in z.namelist() if n.endswith('/end2end.onnx')]; assert len(names)==1; model=z.read(names[0]); assert hashlib.sha256(model).hexdigest()=='62425affc6b9edba8f8a65f55f5e278fec5d905d0c90578e0f8503bdf3954587','pose coordinate checksum mismatch'; p=pathlib.Path('/opt/models/rtmpose-l-384x288.onnx'); p.write_bytes(model); p.chmod(0o644)"
COPY licenses /app/licenses
COPY server.py /app/server.py
COPY face_guard.py /app/face_guard.py
COPY body_guard.py /app/body_guard.py
COPY pose_precision.py /app/pose_precision.py
COPY memory_sessions.py /app/memory_sessions.py
COPY processing_queue.py /app/processing_queue.py
COPY visible_geometry.py /app/visible_geometry.py
COPY matte.py /app/matte.py
COPY garment_guard.py /app/garment_guard.py
ENV NUMBA_CACHE_DIR=/tmp/numba XDG_CACHE_HOME=/tmp/cache HOME=/tmp
USER 65534:65534
EXPOSE 7000
CMD ["python", "server.py"]
