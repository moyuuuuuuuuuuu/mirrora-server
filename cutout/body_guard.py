"""Conservative 2D landmark checks, not a measurement of hidden body shape."""
import io
import os
import numpy as np
import mediapipe as mp
from PIL import Image, ImageDraw
from face_guard import decode

JOINTS = [11, 12, 13, 14, 15, 16, 23, 24, 25, 26, 27, 28]
LIMBS = [(11,13),(13,15),(12,14),(14,16),(23,25),(25,27),(24,26),(26,28)]

def validate_landmarks(landmarks):
    # A cropped photo is different from an occluded/uncertain joint. Do not
    # silently synthesize the missing legs or call it a provider failure.
    if any(not .01<landmarks[i].x<.99 or not .01<landmarks[i].y<.99 for i in JOINTS):
        raise ValueError('body_frame_incomplete')
    if any(min(landmarks[i].visibility,landmarks[i].presence)<.65 for i in JOINTS):
        raise ValueError('body_limbs_occluded')

def geometry(p):
    shoulders = (p[11]+p[12])/2
    hips = (p[23]+p[24])/2
    torso = np.linalg.norm(shoulders-hips)
    if torso < 30:
        raise ValueError('body_not_clear')
    lengths = np.array([np.linalg.norm(p[a]-p[b]) for a,b in LIMBS+[(11,12),(23,24)]])/torso
    if np.min(lengths) < .12:
        raise ValueError('body_not_clear')
    return (p[JOINTS]-hips)/torso, lengths

def compare(source, result, pose=False):
    a, al = geometry(source)
    b, bl = geometry(result)
    # This is a rejection gate only. Never stretch the output to pass it.
    if np.max(np.abs(bl/al-1)) > (.15 if pose else .08):
        raise ValueError('body_proportions_changed')
    if not pose and np.max(np.linalg.norm(a-b, axis=1)) > .10:
        raise ValueError('body_pose_changed')
    # Torso-normalized limbs alone miss a smaller body under a larger head.
    def head_ratio(p):
        shoulder=(p[11]+p[12])/2;hip=(p[23]+p[24])/2
        torso=np.linalg.norm(shoulder-hip)
        return np.array([np.linalg.norm(p[2]-p[5]),np.linalg.norm((p[2]+p[5])/2-shoulder)])/torso
    ah,bh=head_ratio(source),head_ratio(result)
    if np.any(ah<.02) or np.any(bh<.02):raise ValueError('body_not_clear')
    if np.max(np.abs(bh/ah-1))>(.15 if pose else .08):raise ValueError('body_proportions_changed')
    if pose:
        shoulder=(result[11]+result[12])/2;hip=(result[23]+result[24])/2
        if shoulder[1]>=hip[1] or abs(shoulder[0]-hip[0])>np.linalg.norm(shoulder-hip)*.15:
            raise ValueError('body_pose_changed')
        for top,knee,ankle in [(23,25,27),(24,26,28)]:
            u=result[top]-result[knee];v=result[ankle]-result[knee]
            if np.dot(u,v)/(np.linalg.norm(u)*np.linalg.norm(v))>-.92:
                raise ValueError('body_pose_changed')

class BodyGuard:
    def __init__(self):
        self.detector = mp.tasks.vision.PoseLandmarker.create_from_options(
            mp.tasks.vision.PoseLandmarkerOptions(
                base_options=mp.tasks.BaseOptions(model_asset_path=os.getenv('POSE_MODEL','/opt/models/pose_landmarker_full.task')),
                running_mode=mp.tasks.vision.RunningMode.IMAGE, num_poses=2,
                min_pose_detection_confidence=.65, min_pose_presence_confidence=.65))

    def locate(self, data):
        rgba = decode(data)
        h,w = rgba.shape[:2]
        alpha = rgba[:,:,3:4].astype(np.float32)/255
        rgb = np.uint8(np.round(rgba[:,:,:3]*alpha+238*(1-alpha)))
        detected = self.detector.detect(mp.Image(image_format=mp.ImageFormat.SRGB,data=np.ascontiguousarray(rgb)))
        if len(detected.pose_landmarks) != 1:
            raise ValueError('body_not_clear')
        landmarks = detected.pose_landmarks[0]
        validate_landmarks(landmarks)
        p = np.array([[v.x*w,v.y*h] for v in landmarks])
        geometry(p)
        return p

    def check(self, source, result, pose=False):
        compare(self.locate(source),self.locate(result),pose)

    def guide(self, source):
        p = self.locate(source)
        # Neutral standing diagram uses the input's projected bone lengths.
        # It is a reference, not an inferred 3D reconstruction.
        q = p.copy()
        shoulder_width=np.linalg.norm(p[11]-p[12]); hip_width=np.linalg.norm(p[23]-p[24])
        torso=np.linalg.norm((p[11]+p[12]-p[23]-p[24])/2)
        q[11]=[-shoulder_width/2,0]; q[12]=[shoulder_width/2,0]
        q[23]=[-hip_width/2,torso]; q[24]=[hip_width/2,torso]
        for a,b in LIMBS:
            side=-1 if a%2 else 1
            dx=.16*side if a in (11,12,13,14) else .04*side
            q[b]=q[a]+np.array([dx,np.sqrt(1-dx*dx)])*np.linalg.norm(p[a]-p[b])
        points=q[JOINTS]; low=points.min(0); high=points.max(0)
        scale=min(600/(high[0]-low[0]),780/(high[1]-low[1]))
        q=(q-np.array([(high[0]+low[0])/2,low[1]]))*scale+np.array([384,180])
        image=Image.new('RGB',(768,1152),(238,235,229)); draw=ImageDraw.Draw(image)
        for a,b in LIMBS+[(11,12),(11,23),(12,24),(23,24)]:
            draw.line([tuple(q[a]),tuple(q[b])],fill=(60,75,85),width=10)
        for i in JOINTS:
            x,y=q[i];draw.ellipse((x-8,y-8,x+8,y+8),fill=(80,100,110))
        draw.ellipse((344,65,424,155),outline=(60,75,85),width=8)
        output=io.BytesIO();image.save(output,format='PNG');return output.getvalue()
