"""Deterministic face preservation, with no generative face restoration.

Only a similarity transform is allowed: no per-feature warping, relighting,
beautification or skin smoothing. Ambiguous faces/poses fail closed.
"""
import io
import os
import hashlib
import cv2
import numpy as np
import mediapipe as mp
from PIL import Image, ImageOps
from matte import background_hint,png_options

OVAL = [10,338,297,332,284,251,389,356,454,323,361,288,397,365,379,378,400,377,152,148,176,149,150,136,172,58,132,93,234,127,162,21,54,103,67,109]
ANCHORS = [33,133,362,263,1,61,291]


def decode(data):
    with Image.open(io.BytesIO(data)) as image:
        if image.width * image.height > 20_000_000:
            raise ValueError("face_protection_failed")
        return np.array(ImageOps.exif_transpose(image).convert("RGBA"))


class FaceGuard:
    def __init__(self):
        model=os.getenv("FACE_MODEL", "/opt/models/face_landmarker.task")
        with open(model,'rb') as file:self.model_sha256=hashlib.sha256(file.read()).hexdigest()
        self.detector = mp.tasks.vision.FaceLandmarker.create_from_options(
            mp.tasks.vision.FaceLandmarkerOptions(
                base_options=mp.tasks.BaseOptions(model_asset_path=model),
                running_mode=mp.tasks.vision.RunningMode.IMAGE,
                num_faces=2, min_face_detection_confidence=0.65,
                min_face_presence_confidence=0.65,
                output_facial_transformation_matrixes=True))

    def locate(self, rgba):
        h,w = rgba.shape[:2]
        # Transparent pixels must not turn into a black frame for detection.
        alpha = rgba[:,:,3:4].astype(np.float32)/255
        rgb = np.uint8(np.round(rgba[:,:,:3]*alpha + 238*(1-alpha)))
        # Full-body portraits become too small inside the detector's square
        # input. Scan overlapping square regions as well, then deduplicate.
        regions=[(0,0,w,h)]
        side=min(w,h)
        if max(w,h)>side*1.4:
            extent=max(w,h)-side
            positions=list(range(0,extent+1,max(1,int(side*0.6))))
            if positions[-1]!=extent: positions.append(extent)
            if len(positions)>16: raise ValueError("face_not_clear")
            regions += [(0,p,side,side) if h>w else (p,0,side,side) for p in positions]
        faces=[]
        for x,y,rw,rh in regions:
            found = self.detector.detect(mp.Image(image_format=mp.ImageFormat.SRGB, data=np.ascontiguousarray(rgb[y:y+rh,x:x+rw])))
            for face,transform in zip(found.face_landmarks,found.facial_transformation_matrixes):
                points=np.array([[p.x*rw+x,p.y*rh+y] for p in face],dtype=np.float32)
                center=points[OVAL].mean(0)
                width=float(np.ptp(points[OVAL,0]))
                if not any(np.linalg.norm(center-f[0][OVAL].mean(0))<width*0.4 for f in faces):
                    faces.append((points,transform))
        if len(faces) != 1:
            raise ValueError("face_not_clear")
        points,transform=faces[0]
        oval = points[OVAL]
        if np.ptp(oval[:,0]) < 64 or np.ptp(oval[:,1]) < 80:
            raise ValueError("face_not_clear")
        if np.any(oval < 2) or np.any(oval[:,0] > w-3) or np.any(oval[:,1] > h-3):
            raise ValueError("face_not_clear")
        # Refuse extreme yaw/pitch; a flat transplant cannot safely reconstruct it.
        rotation = np.array(transform)[:3,:3]
        rotation = rotation / np.linalg.norm(rotation,axis=0)
        if abs(rotation[2,0]) > 0.55 or abs(rotation[2,1]) > 0.55:
            raise ValueError("face_pose_changed")
        return points,rotation

    def validate(self, data):
        self.locate(decode(data))

    def align_comparison(self, source_data, result_data):
        source,result=decode(source_data),decode(result_data)
        src,_=self.locate(source);dst,_=self.locate(result)
        # Display registration only: uniform scale + translation, never warp
        # anatomy or replace the saved generation. Align eye midpoint and span.
        a=src[[33,263]];b=dst[[33,263]]
        scale=float(np.linalg.norm(a[0]-a[1])/np.linalg.norm(b[0]-b[1]))
        if not .25<scale<4: raise ValueError('face_pose_changed')
        offset=a.mean(0)-scale*b.mean(0)
        matrix=np.array([[scale,0,offset[0]],[0,scale,offset[1]]],np.float32)
        h,w=source.shape[:2]
        # Premultiplied alpha prevents dark fringes after resampling.
        rgba=result.astype(np.float32)/255;rgba[:,:,:3]*=rgba[:,:,3:4]
        out=cv2.warpAffine(rgba,matrix,(w,h),flags=cv2.INTER_LINEAR)
        np.divide(out[:,:,:3],out[:,:,3:4],out=out[:,:,:3],where=out[:,:,3:4]>0)
        output=io.BytesIO();Image.fromarray(np.uint8(np.round(np.clip(out,0,1)*255))).save(output,format='PNG')
        return output.getvalue()

    def protect(self, source_data, result_data):
        source,result = decode(source_data),decode(result_data)
        src,rs = self.locate(source)
        dst,rd = self.locate(result)
        if abs(rs[2,0]-rd[2,0]) > 0.16 or abs(rs[2,1]-rd[2,1]) > 0.16:
            raise ValueError("face_pose_changed")
        matrix = similarity(src[ANCHORS],dst[ANCHORS])
        transformed = cv2.transform(src[None,:,:],matrix)[0]
        eye_distance = np.linalg.norm(dst[33]-dst[263])
        residual = np.linalg.norm(transformed[ANCHORS]-dst[ANCHORS],axis=1)
        if residual.max() > eye_distance*0.13:
            raise ValueError("face_pose_changed")
        # Move the generated garment onto the identity canvas. The source face
        # is never resampled to fit a generated head/body.
        inverse=cv2.invertAffineTransform(matrix)
        h,w=source.shape[:2]
        rgba=result.astype(np.float32)/255;rgba[:,:,:3]*=rgba[:,:,3:4]
        aligned=cv2.warpAffine(rgba,inverse,(w,h),flags=cv2.INTER_LINEAR)
        np.divide(aligned[:,:,:3],aligned[:,:,3:4],out=aligned[:,:,:3],where=aligned[:,:,3:4]>0)
        aligned=np.uint8(np.round(np.clip(aligned,0,1)*255))
        output,mask,warped = composite(source,aligned,src[OVAL],np.float32([[1,0,0],[0,1,0]]))
        for point in src[[33,133,362,263,1,61,291,13,14,159,386]]:
            x,y=np.round(point).astype(int)
            if not (0<=y<mask.shape[0] and 0<=x<mask.shape[1]) or mask[y,x]<0.999:
                raise ValueError("face_pose_changed")
        out = io.BytesIO(); Image.fromarray(output).save(out,format="PNG",optimize=True,**png_options(background_hint(result_data)))
        if out.tell() > 5*1024*1024:
            raise ValueError("face_protection_failed")
        return out.getvalue(),mask,warped


def similarity(source,target):
    """Least squares rotation, uniform scale, translation; never shear a face."""
    center_source,center_target = source.mean(0),target.mean(0)
    x,y = source-center_source,target-center_target
    u,_,vt = np.linalg.svd(x.T@y)
    rotation = u@vt
    if np.linalg.det(rotation) <= 0:
        raise ValueError("face_pose_changed")
    scale = np.sum((x@rotation)*y)/np.sum(x*x)
    if not 0.65 <= scale <= 1.55:
        raise ValueError("face_pose_changed")
    matrix = np.zeros((2,3),dtype=np.float32)
    matrix[:,:2] = (scale*rotation).T
    matrix[:,2] = center_target-center_source@matrix[:,:2].T
    return matrix


def composite(source,result,oval,matrix):
    h,w = result.shape[:2]
    warped = cv2.warpAffine(source,matrix,(w,h),flags=cv2.INTER_LINEAR)
    polygon = cv2.transform(oval[None,:,:],matrix)[0]
    hard = np.zeros((h,w),np.uint8)
    cv2.fillConvexPoly(hard,np.round(polygon).astype(np.int32),255)
    # Keep the entire facial oval, including the jaw, exact. Blend only outside
    # the face, rather than mixing generated cheeks into its inner boundary.
    feather = max(2.0,float(np.ptp(polygon[:,0]))*0.03)
    distance = cv2.distanceTransform(255-hard,cv2.DIST_L2,5)
    mask = np.maximum(1-distance/feather,0)
    if np.any((mask > 0.99) & (warped[:,:,3] < 245)):
        raise ValueError("face_not_clear")
    alpha = mask[:,:,None]
    output = np.uint8(np.round(warped*alpha+result*(1-alpha)))
    return output,mask,warped
