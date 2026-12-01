"""Conservative 2D landmark checks, not a measurement of hidden body shape."""
import io
import os
import numpy as np
import mediapipe as mp
from PIL import Image, ImageDraw
from face_guard import decode

JOINTS = [11, 12, 13, 14, 15, 16, 23, 24, 25, 26, 27, 28]
LIMBS = [(11,13),(13,15),(12,14),(14,16),(23,25),(25,27),(24,26),(26,28)]


class BodyCheckFailure(ValueError):
    def __init__(self,code,report):
        super().__init__(code)
        self.report=report


def diagnostic_report(source,result,a,b):
    """Evidence only: never replace landmarks or change the rejection gate."""
    ag,al=geometry(a);bg,bl=geometry(b)
    same_canvas=source.shape==result.shape
    joints=[]
    for i in JOINTS:
        x,y=map(int,np.round(a[i]))
        x0,x1=max(0,x-35),min(source.shape[1],x+36)
        y0,y1=max(0,y-35),min(source.shape[0],y+36)
        exact=None
        if same_canvas and x0<x1 and y0<y1:
            exact=bool(np.array_equal(source[y0:y1,x0:x1],result[y0:y1,x0:x1]))
        joints.append({'index':i,'source_xy':a[i].tolist(),'result_xy':b[i].tolist(),
                       'displacement_px':float(np.linalg.norm(b[i]-a[i])),
                       'source_patch_bounds':[x0,y0,x1,y1],'source_patch_exact':exact})
    segments=LIMBS+[(11,12),(23,24)]
    segment_evidence=[]
    for start,end in segments:
        points=np.vstack([a[[start,end]],b[[start,end]]])
        lo=np.floor(points.min(0)).astype(int)-35;hi=np.ceil(points.max(0)).astype(int)+36
        x0,y0=max(0,int(lo[0])),max(0,int(lo[1]))
        x1,y1=min(source.shape[1],int(hi[0])),min(source.shape[0],int(hi[1]))
        exact=None
        if same_canvas and x0<x1 and y0<y1:
            exact=bool(np.array_equal(source[y0:y1,x0:x1],result[y0:y1,x0:x1]))
        segment_evidence.append({'joints':[start,end],'bounds':[x0,y0,x1,y1],
                                 'pixels_exact':exact})
    def head_and_torso(p):
        shoulder=(p[11]+p[12])/2;hip=(p[23]+p[24])/2
        torso=float(np.linalg.norm(shoulder-hip))
        return np.array([np.linalg.norm(p[2]-p[5]),np.linalg.norm((p[2]+p[5])/2-shoulder)])/torso,torso
    ah,at=head_and_torso(a);bh,bt=head_and_torso(b)
    absolute_change=np.array([np.linalg.norm(b[start]-b[end])/np.linalg.norm(a[start]-a[end])-1 for start,end in segments])
    for evidence,absolute,normalized in zip(segment_evidence,absolute_change,bl/al-1):
        evidence['absolute_length_change']=float(absolute)
        evidence['normalized_length_change']=float(normalized)
        # Equal pixels prove that this visible segment was not geometrically
        # edited. They do NOT prove that the changed/occluded torso is correct,
        # nor cancel a failure caused by a different torso denominator.
        evidence['evidence_class']='unchanged_pixels' if evidence['pixels_exact'] else 'changed_or_unaligned_pixels_unresolved'
        evidence['estimator_drift_in_unchanged_segment']=bool(evidence['pixels_exact'] and abs(absolute)>1e-6)
    return {'version':1,'same_canvas':same_canvas,'patch_radius_px':35,
            'normalized_length_change':(bl/al-1).tolist(),
            'segments':[list(v) for v in segments],
            'segment_evidence':segment_evidence,
            'source_torso_px':at,'result_torso_px':bt,
            'torso_length_change':bt/at-1,
            'assessment':'diagnostic_only_not_anatomical_ground_truth',
            'head_ratio_change':[float(y/x-1) if x>.0001 else None for x,y in zip(ah,bh)],
            'normalized_joint_displacement':np.linalg.norm(bg-ag,axis=1).tolist(),
            'joints':joints}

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
        a,b=self.locate(source),self.locate(result)
        try:
            compare(a,b,pose)
        except ValueError as error:
            report=diagnostic_report(decode(source),decode(result),a,b)
            raise BodyCheckFailure(str(error),report) from error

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
