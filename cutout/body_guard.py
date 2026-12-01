"""Conservative 2D landmark checks, not a measurement of hidden body shape."""
import io
import os
import hashlib
import numpy as np
import mediapipe as mp
from PIL import Image, ImageDraw
from face_guard import FaceGuard,decode
from visible_geometry import visible_geometry
from pose_precision import PosePrecision

JOINTS = [11, 12, 13, 14, 15, 16, 23, 24, 25, 26, 27, 28]
LIMBS = [(11,13),(13,15),(12,14),(14,16),(23,25),(25,27),(24,26),(26,28)]
DEFAULT_POSE_MODEL='/opt/models/pose_landmarker_heavy.task'

def fixed_pose_image(points,size,silhouette=None,photo=None):
    """A model reference on the original canvas; never corrects/reposes it."""
    image=Image.new('RGB',size,(238,235,229))
    if silhouette is not None:
        alpha=np.asarray(silhouette)
        if alpha.shape!=(size[1],size[0]) or not np.any(alpha>127) or np.all(alpha>127):
            raise ValueError('body_not_clear')
        # Visible photographic outline only, not a reconstruction of anatomy
        # underneath clothes. No dilation, scaling, centering or reposing.
        image.paste((170,176,180),(0,0,size[0],size[1]),Image.fromarray(alpha.astype(np.uint8)))
    if photo is not None:
        rgba=np.asarray(photo)
        if rgba.shape!=(size[1],size[0],4):raise ValueError('body_not_clear')
        # Generation reference only: preserve photographic clothing/limb cues
        # rather than replacing them with a flat gray silhouette. No resampling
        # or body fitting. The independent checks never consume this overlay.
        image=Image.alpha_composite(Image.new('RGBA',size,(238,235,229,255)),Image.fromarray(rgba.astype(np.uint8))).convert('RGB')
    draw=ImageDraw.Draw(image)
    width=max(2,round(min(size)*.009));radius=max(3,width)
    for a,b in LIMBS+[(11,12),(11,23),(12,24),(23,24)]:
        draw.line([tuple(points[a]),tuple(points[b])],fill=(55,85,110),width=width)
    head=(points[2]+points[5])/2;shoulder=(points[11]+points[12])/2
    if photo is None:draw.line([tuple(head),tuple(shoulder)],fill=(55,85,110),width=width)
    for p in ([head,*points[JOINTS]] if photo is None else points[JOINTS]):
        x,y=p;draw.ellipse((x-radius,y-radius,x+radius,y+radius),fill=(45,105,130))
    output=io.BytesIO();image.save(output,format='PNG');return output.getvalue()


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
            'visible_geometry':visible_geometry(source,result,a),
            'normalized_length_change':(bl/al-1).tolist(),
            'segments':[list(v) for v in segments],
            'segment_evidence':segment_evidence,
            'source_torso_px':at,'result_torso_px':bt,
            'torso_length_change':bt/at-1,
            'fixed_canvas_length_change':absolute_change.tolist()+[bt/at-1]+[(float(y)/float(x))*(bt/at)-1 if x>.0001 else None for x,y in zip(ah,bh)],
            'fixed_canvas_measurements':['left_upper_arm','left_forearm','right_upper_arm','right_forearm','left_thigh','left_lower_leg','right_thigh','right_lower_leg','shoulder_width','hip_width','torso','eye_span','head_to_shoulder'],
            'fixed_canvas_joint_displacement':(np.linalg.norm(b[JOINTS]-a[JOINTS],axis=1)/at).tolist(),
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


def compare_fixed_canvas(source, result):
    """Same person canvas: test lengths separately, without a moving divisor.

    Generic compare intentionally removes global scale/translation for pose
    candidates. An aligned garment composite has neither freedom: using two
    estimated torso lengths compounds independent estimator errors and can
    hide a uniform body scaling. Keep the same 8% and .10 limits, but measure
    torso, limbs, head and displacement independently in source coordinates.
    """
    geometry(source);geometry(result)
    def measurements(p):
        shoulder=(p[11]+p[12])/2;hip=(p[23]+p[24])/2
        return np.array([np.linalg.norm(p[a]-p[b]) for a,b in LIMBS+[(11,12),(23,24)]]+
                        [np.linalg.norm(shoulder-hip),np.linalg.norm(p[2]-p[5]),
                         np.linalg.norm((p[2]+p[5])/2-shoulder)])
    a,b=measurements(source),measurements(result)
    if not np.all(np.isfinite(a)) or not np.all(np.isfinite(b)) or np.any(a<=0) or np.any(b<=0):
        raise ValueError('body_not_clear')
    if np.max(np.abs(b/a-1))>.08:
        raise ValueError('body_proportions_changed')
    if np.max(np.linalg.norm(result[JOINTS]-source[JOINTS],axis=1))/a[10]>.10:
        raise ValueError('body_pose_changed')

class BodyGuard:
    def __init__(self,face_guard=None):
        model=os.getenv('POSE_MODEL',DEFAULT_POSE_MODEL)
        with open(model,'rb') as file:self.eligibility_model_sha256=hashlib.sha256(file.read()).hexdigest()
        self.precision=PosePrecision()
        self.model_sha256=self.precision.model_sha256
        # Whole-body SimCC bins are several original pixels wide. They cannot
        # reliably measure eye span in a small full-length face. Use the same
        # dedicated facial model on EVERY image, not a fallback after rejection.
        self.face_guard=FaceGuard() if face_guard is None else face_guard
        self.head_model_sha256=self.face_guard.model_sha256
        self.detector = mp.tasks.vision.PoseLandmarker.create_from_options(
            mp.tasks.vision.PoseLandmarkerOptions(
                base_options=mp.tasks.BaseOptions(model_asset_path=model),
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
        # Keep independent person-count/presence/crop eligibility above. Every
        # eligible image then uses the same coordinate model, without fallback,
        # smoothing, source landmark substitution, or per-image view selection.
        p = self.precision.locate(rgb)
        face,_=self.face_guard.locate(rgba)
        eyes=np.array([face[[362,263]].mean(0),face[[33,133]].mean(0)])
        if eyes.shape!=(2,2) or not np.all(np.isfinite(eyes)):
            raise ValueError('body_not_clear')
        # Independently measured eye centers, never copied from the reference.
        # Limb/torso points and all comparison functions/thresholds are unchanged.
        p[[2,5]]=eyes
        geometry(p)
        return p

    def fixed_guide(self,data):
        rgba=decode(data);points=self.locate(data)
        return fixed_pose_image(points,(rgba.shape[1],rgba.shape[0]),rgba[:,:,3],rgba)

    def check(self, source, result, pose=False, upper=False, preserved=None):
        a,b=self.locate(source),self.locate(result)
        preservation_evidence=None
        try:
            if upper:
                # Upper-only editing has no authority to modify visible legs.
                # Additional pixel veto; geometric checks still run afterwards.
                if decode(source).shape!=decode(result).shape:
                    raise ValueError('body_pose_changed')
                evidence=visible_geometry(decode(source if preserved is None else preserved),decode(result),a)
                preservation_evidence=evidence
                if not evidence['same_canvas'] or any(
                    v['rgba_changed_pixels'] for v in evidence.get('regions',[])
                    if v['region']=='lower_visible'
                ):
                    raise ValueError('body_pose_changed')
            if upper:
                compare_fixed_canvas(a,b)
            else:
                compare(a,b,pose)
        except ValueError as error:
            report=diagnostic_report(decode(source),decode(result),a,b)
            if getattr(self,'model_sha256',None):report['pose_model_sha256']=self.model_sha256
            if getattr(self,'eligibility_model_sha256',None):report['eligibility_model_sha256']=self.eligibility_model_sha256
            if getattr(self,'head_model_sha256',None):
                report['head_model_sha256']=self.head_model_sha256
                report['head_coordinates']='independent_facial_corner_midpoints_every_image'
            if preservation_evidence is not None:report['preserved_look_geometry']=preservation_evidence
            report['measurement_frame']='fixed_source_canvas' if upper else 'independent_torso_normalization'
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
