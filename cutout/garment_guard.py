"""Local garment segmentation and exact preservation, never image generation."""
import io
import cv2
import numpy as np
from PIL import Image
from rembg import new_session
from face_guard import decode
from scipy.interpolate import RBFInterpolator

class GarmentGuard:
    def __init__(self,body_guard=None):
        self.session=new_session('u2net_cloth_seg',providers=['CPUExecutionProvider'])
        self.body_guard=body_guard

    def mask(self,rgba):
        alpha=rgba[:,:,3:4].astype(np.float32)/255
        rgb=np.uint8(np.round(rgba[:,:,:3]*alpha+238*(1-alpha)))
        mask=np.array(self.session.predict(Image.fromarray(rgb),cloth_category='upper')[0])
        mask=np.where(rgba[:,:,3]>32,mask,0).astype(np.uint8)
        count,labels,stats,_=cv2.connectedComponentsWithStats(np.uint8(mask>127),8)
        if count>1:
            largest=1+int(np.argmax(stats[1:,cv2.CC_STAT_AREA]))
            mask=np.uint8(labels==largest)*255
            mask=cv2.morphologyEx(mask,cv2.MORPH_CLOSE,np.ones((3,3),np.uint8))
        if np.count_nonzero(mask>127)<rgba.shape[0]*rgba.shape[1]*.02:
            raise ValueError('garment_region_not_clear')
        return mask

    def protect(self,source_data,result_data):
        source,result=decode(source_data),decode(result_data)
        if source.shape!=result.shape:raise ValueError('edit_region_canvas_mismatch')
        a,b=self.mask(source),self.mask(result)
        # Include the old fabric's antialiased fringe, otherwise a thin outline
        # of the original shirt can remain around the new garment.
        a=cv2.dilate(a,np.ones((7,7),np.uint8))
        protected=np.zeros(source.shape[:2],np.uint8)
        if getattr(self,'body_guard',None) is not None:
            s=self.body_guard.locate(source_data);r=self.body_guard.locate(result_data)
            h,w=source.shape[:2]
            indices=[0,11,12,13,14,15,16,23,24]
            corners=np.array([[0,0],[w-1,0],[0,h-1],[w-1,h-1]],float)
            target=np.vstack([s[indices],corners]);origin=np.vstack([r[indices],corners])
            yy,xx=np.mgrid[:h,:w]
            # Smooth fabric displacement avoids skinny triangles around nearly
            # collinear wrists/hips. The original person is never resampled.
            mapper=RBFInterpolator(target,origin-target,kernel='thin_plate_spline',smoothing=2)
            grid=np.column_stack([xx.ravel(),yy.ravel()])
            delta=np.vstack([mapper(grid[i:i+32768]) for i in range(0,len(grid),32768)])
            coords=(grid+delta).reshape(h,w,2).astype(np.float32)
            dx_y,dx_x=np.gradient(coords[:,:,0]);dy_y,dy_x=np.gradient(coords[:,:,1])
            jac=dx_x*dy_y-dx_y*dy_x
            if np.any((jac<.5)|(jac>2)):raise ValueError('garment_region_not_clear')
            # Warp fabric only, never the original human pixels. Joint targets
            # come from the immutable input; detection thresholds stay unchanged.
            rgb=result.astype(np.float32);rgb[:,:,:3]*=rgb[:,:,3:4]/255
            warped=cv2.remap(rgb,coords[:,:,0],coords[:,:,1],cv2.INTER_LINEAR)
            np.divide(warped[:,:,:3],warped[:,:,3:4]/255,out=warped[:,:,:3],where=warped[:,:,3:4]>0)
            result=np.uint8(np.round(np.clip(warped,0,255)))
            b=cv2.remap(b,coords[:,:,0],coords[:,:,1],cv2.INTER_LINEAR)
            # Clothing parser occasionally labels lower-body shadows as upper
            # wear; do not let these fragments edit trousers or feet.
            torso=np.linalg.norm((s[11]+s[12]-s[23]-s[24])/2)
            top=int(min(s[11,1],s[12,1])-.3*torso)
            bottom=int(max(s[23,1],s[24,1])+.18*torso)
            a[:max(0,top)]=0;b[:max(0,top)]=0;a[bottom:]=0;b[bottom:]=0
            for hand in [[15,17,19,21],[16,18,20,22]]:
                cv2.fillConvexPoly(protected,cv2.convexHull(np.round(s[hand]).astype(np.int32)),255)
            radius=max(3,round(torso*.025))
            protected=cv2.dilate(protected,cv2.getStructuringElement(cv2.MORPH_ELLIPSE,(radius*2+1,radius*2+1)))
        # The union also clears old fabric where the new silhouette is smaller.
        hard=np.uint8((np.maximum(a,b)>127)*255)
        hard[protected>0]=0
        # Feather inward only. Every pixel outside the clothing mask is exact.
        weight=np.minimum(cv2.distanceTransform(hard,cv2.DIST_L2,5)/2,1)[:,:,None]
        sa=source[:,:,3:4].astype(float)/255;ra=result[:,:,3:4].astype(float)/255
        alpha=sa*(1-weight)+ra*weight
        rgb=source[:,:,:3]*sa*(1-weight)+result[:,:,:3]*ra*weight
        np.divide(rgb,alpha,out=rgb,where=alpha>0)
        out=np.uint8(np.round(np.clip(np.concatenate([rgb,alpha*255],axis=2),0,255)))
        out[hard==0]=source[hard==0]
        buf=io.BytesIO();Image.fromarray(out).save(buf,format='PNG');return buf.getvalue()
