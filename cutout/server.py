"""Private CPU person extraction. Receives bytes only; never fetches input URLs."""
import io
import math
import struct
import json
import cv2
import numpy as np
import onnxruntime as ort
ort.disable_telemetry_events()
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from PIL import Image, ImageOps
from rembg import remove
from memory_sessions import new_cpu_session
from processing_queue import ProcessingQueue
from rembg.bg import alpha_matting_cutout
from face_guard import FaceGuard
from body_guard import BodyGuard
from garment_guard import GarmentGuard
from matte import person_mask, clean_matte, guided_edges, estimate_background_hint, png_options, defringe_uniform_background

Image.MAX_IMAGE_PIXELS = 20_000_000
session = new_cpu_session("u2net_human_seg")
detail_session = new_cpu_session("isnet-general-use")
processing_queue = ProcessingQueue()
face_guard = FaceGuard()
body_guard = BodyGuard(face_guard)
garment_guard = GarmentGuard(body_guard)


def camera_roll(source):
    """Use agreement between long background verticals, never a person's pose."""
    rgb = np.array(source.convert("RGB"))
    height, width = rgb.shape[:2]
    edges = cv2.Canny(cv2.cvtColor(rgb, cv2.COLOR_RGB2GRAY), 70, 160)
    lines = cv2.HoughLinesP(edges, 1, np.pi/720, threshold=70,
                            minLineLength=height*0.3, maxLineGap=12)
    candidates = []
    if lines is None:
        return 0.0
    for x1,y1,x2,y2 in lines.reshape(-1,4):
        if y2 == y1:
            continue
        midpoint = (x1+x2)/2
        # Person is generally central; only use outer architecture as evidence.
        if width*0.25 < midpoint < width*0.75:
            continue
        angle = math.degrees(math.atan((float(x2)-x1)/(float(y2)-y1)))
        if abs(angle) <= 10:
            candidates.append((angle,midpoint))
    if len(candidates) < 3 or np.ptp([x[1] for x in candidates]) < width*0.5:
        return 0.0
    angles = np.array([x[0] for x in candidates]); median = float(np.median(angles))
    if np.median(np.abs(angles-median)) > 0.8 or np.mean(np.abs(angles-median)<1.5)<0.8:
        return 0.0
    return -median if abs(median) >= 0.5 else 0.0


def correct(source, rotation=0, perspective=0):
    if rotation:
        source = source.rotate(rotation, resample=Image.Resampling.BICUBIC, expand=True)
    if perspective:
        w,h = source.size
        # A bounded trapezoidal correction; user chooses direction and amount.
        inset = abs(perspective)*w/2
        before=np.float32([[0,0],[w,0],[w,h],[0,h]])
        after=np.float32([[inset,0],[w-inset,0],[w,h],[0,h]] if perspective>0 else [[0,0],[w,0],[w-inset,h],[inset,h]])
        matrix=cv2.getPerspectiveTransform(before,after)
        source=Image.fromarray(cv2.warpPerspective(np.array(source),matrix,(w,h),flags=cv2.INTER_CUBIC,borderMode=cv2.BORDER_CONSTANT))
    return source


def extract(data, rotation=0, perspective=0, auto=False):
    with Image.open(io.BytesIO(data)) as source:
        if source.width * source.height > 20_000_000:
            raise ValueError("dimensions")
        source = ImageOps.exif_transpose(source).convert("RGBA")
        source.thumbnail((1536, 1536), Image.Resampling.LANCZOS)
        source = correct(source, rotation + (camera_roll(source) if auto else 0), perspective)
        # Human-only mask excludes furniture. The high-resolution mask resolves
        # hair strands and gaps between limbs that the coarse human model misses.
        human = np.array(remove(source, session=session, only_mask=True))
        detail = np.array(remove(source, session=detail_session, only_mask=True))
        mask = guided_edges(person_mask(human,detail),source)
        hint = estimate_background_hint(source,mask)
        result = alpha_matting_cutout(source,Image.fromarray(mask),240,10,3)
        result = clean_matte(result,mask)
        result = defringe_uniform_background(source,result,mask,hint)
    alpha = result.getchannel("A")
    # Ignore weak background specks when sizing the stage, retain soft hair edges.
    bounds = alpha.point(lambda p: 255 if p > 32 else 0).getbbox()
    if bounds is None or (bounds[2]-bounds[0])*(bounds[3]-bounds[1]) < result.width*result.height*0.02:
        raise ValueError("person_missing")
    pad = max(8, round(max(result.size) * 0.015))
    bounds = (max(0,bounds[0]-pad), max(0,bounds[1]-pad), min(result.width,bounds[2]+pad), min(result.height,bounds[3]+pad))
    result = result.crop(bounds)
    # Always leave a transparent safety margin; no floor, room or generated pixels.
    canvas = Image.new("RGBA", (result.width+16,result.height+16))
    canvas.paste(result,(8,8))
    output = io.BytesIO(); canvas.save(output, format="PNG", optimize=True, **png_options(hint))
    if output.tell() > 5*1024*1024:
        raise ValueError("output_size")
    return output.getvalue()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass  # Do not log photos, signed URLs, or request bodies.

    def do_GET(self):
        self.send_response(200 if self.path == "/healthz" else 404)
        self.end_headers()

    def do_POST(self):
        if self.path not in ("/remove", "/face/validate", "/face/protect", "/face/compare", "/face/garment-upper", "/face/garment-upper-base", "/face/garment-full-base", "/face/garment-upper-plate", "/face/garment-lower-material", "/face/garment-lower-plate", "/body/validate", "/body/check", "/body/upper-check", "/body/upper-base-check", "/body/pose-check", "/body/guide", "/body/fixed-guide"):
            self.send_error(404); return
        try:
            size = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            size = 0
        if not 0 < size <= 20*1024*1024+(12 if self.path=='/face/garment-upper-plate' else 0):
            self.send_error(413); return
        lease=processing_queue.reserve()
        if lease is None or not lease.acquire():
            self.send_error(503); return
        try:
            self.connection.settimeout(30)
            data = self.rfile.read(size)
            if len(data) != size:
                raise ValueError("incomplete_body")
            if self.path.startswith('/body/'):
                if self.path in ('/body/guide','/body/fixed-guide'):
                    output=body_guard.fixed_guide(data) if self.path=='/body/fixed-guide' else body_guard.guide(data)
                    self.send_response(200);self.send_header('Content-Type','image/png');self.send_header('Content-Length',str(len(output)))
                    self.end_headers();self.wfile.write(output);return
                if self.path == '/body/upper-base-check':
                    if len(data)<8:raise ValueError('body_not_clear')
                    base_size,old_size=struct.unpack('>II',data[:8])
                    remaining=len(data)-8-base_size-old_size
                    if not all(0<n<=5*1024*1024 for n in (base_size,old_size,remaining)):
                        raise ValueError('body_not_clear')
                    body_guard.check(data[8:8+base_size],data[8+base_size+old_size:],upper=True,preserved=data[8+base_size:8+base_size+old_size])
                elif self.path == '/body/validate':
                    body_guard.locate(data)
                else:
                    if len(data)<4: raise ValueError('body_not_clear')
                    split=struct.unpack('>I',data[:4])[0]
                    if not 0<split<=5*1024*1024 or len(data)<=4+split: raise ValueError('body_not_clear')
                    body_guard.check(data[4:4+split],data[4+split:],self.path=='/body/pose-check',self.path=='/body/upper-check')
                self.send_response(204);self.end_headers();return
            if self.path == "/face/validate":
                face_guard.validate(data)
                self.send_response(204); self.end_headers(); return
            if self.path in ('/face/garment-lower-material','/face/garment-lower-plate'):
                output=garment_guard.lower_material(data,preserve_canvas=self.path.endswith('-plate'))
                self.send_response(200);self.send_header('Content-Type','image/png');self.send_header('Content-Length',str(len(output)))
                self.end_headers();self.wfile.write(output);return
            if self.path == '/face/garment-upper-plate':
                if len(data)<12:raise ValueError('face_protection_failed')
                old_size,base_size,plate_size=struct.unpack('>III',data[:12])
                last=12+old_size+base_size+plate_size
                if not all(0<n<=5*1024*1024 for n in (old_size,base_size,plate_size,len(data)-last)):
                    raise ValueError('face_protection_failed')
                output=garment_guard.protect(data[12:12+old_size],data[last:],data[12+old_size:12+old_size+base_size],data[12+old_size+base_size:last])
                self.send_response(200);self.send_header('Content-Type','image/png');self.send_header('Content-Length',str(len(output)))
                self.end_headers();self.wfile.write(output);return
            if self.path in ('/face/garment-upper-base','/face/garment-full-base'):
                if len(data)<8:raise ValueError('face_protection_failed')
                old_size,base_size=struct.unpack('>II',data[:8])
                remaining=len(data)-8-old_size-base_size
                if not all(0<n<=5*1024*1024 for n in (old_size,base_size,remaining)):
                    raise ValueError('face_protection_failed')
                process=garment_guard.protect_full if self.path=='/face/garment-full-base' else garment_guard.protect
                output=process(data[8:8+old_size],data[8+old_size+base_size:],data[8+old_size:8+old_size+base_size])
                self.send_response(200);self.send_header('Content-Type','image/png');self.send_header('Content-Length',str(len(output)))
                self.end_headers();self.wfile.write(output);return
            if self.path in ("/face/protect", "/face/compare", "/face/garment-upper"):
                if len(data) < 4:
                    raise ValueError("face_protection_failed")
                split = struct.unpack(">I",data[:4])[0]
                if not 0 < split <= 5*1024*1024 or len(data)-4-split <= 0:
                    raise ValueError("face_protection_failed")
                if self.path == '/face/garment-upper':
                    output=garment_guard.protect(data[4:4+split],data[4+split:])
                elif self.path == '/face/compare':
                    output=face_guard.align_comparison(data[4:4+split],data[4+split:])
                else:
                    output,_,_ = face_guard.protect(data[4:4+split],data[4+split:])
                self.send_response(200)
                self.send_header("Content-Type", "image/png")
                self.send_header("Content-Length", str(len(output)))
                self.end_headers(); self.wfile.write(output); return
            rotation=float(self.headers.get("X-Cutout-Rotation","0"))
            perspective=float(self.headers.get("X-Cutout-Perspective","0"))
            if not math.isfinite(rotation) or abs(rotation)>12 or not math.isfinite(perspective) or abs(perspective)>0.2:
                raise ValueError("correction_range")
            output = extract(data,rotation,perspective,self.headers.get("X-Cutout-Auto")=="true")
            self.send_response(200)
            self.send_header("Content-Type", "image/png")
            self.send_header("Content-Length", str(len(output)))
            self.end_headers(); self.wfile.write(output)
        except Exception as error:
            code = str(error)
            if self.path.startswith('/body/'):
                if code not in ('body_not_clear','body_frame_incomplete','body_limbs_occluded','body_proportions_changed','body_pose_changed'): code='body_protection_failed'
                self.send_response(422);self.send_header('X-Body-Error',code)
                report=getattr(error,'report',None)
                if report is not None:
                    payload=json.dumps(report,allow_nan=False).encode()
                    self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(payload)))
                    self.end_headers();self.wfile.write(payload)
                else:self.end_headers()
            elif self.path.startswith("/face/"):
                if code not in ("face_not_clear", "face_pose_changed", "garment_region_not_clear", "edit_region_canvas_mismatch"):
                    code = "face_protection_failed"
                self.send_response(422); self.send_header("X-Face-Error",code); self.end_headers()
            else:
                self.send_error(422, "person_cutout_failed")
        finally:
            lease.release()


if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0", 7000), Handler).serve_forever()
