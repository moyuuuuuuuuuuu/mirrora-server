"""Local garment segmentation and exact preservation, never image generation."""
import io
import cv2
import numpy as np
from PIL import Image
from rembg import new_session
from face_guard import decode


def row_runs(row):
    edges=np.diff(np.r_[False,row,False].astype(np.int8))
    return list(zip(np.flatnonzero(edges==1),np.flatnonzero(edges==-1)-1))


def cover_forearm_edges(reference,result,cloth,original_cloth,pose):
    """Expand existing sleeve fabric over small exposed forearm slivers.

    Only fabric is resampled, along its own scanline; no person pixels or joint
    positions move. Missing sleeves, large gaps and non-upright forearms are not
    reconstructed. Those remain visible to the unchanged downstream checks.
    """
    h,w=cloth.shape
    torso=np.linalg.norm((pose[11]+pose[12]-pose[23]-pose[24])/2)
    limit=min(12.,torso*.035)
    result=result.copy();cloth=cloth.copy()
    for elbow,wrist in [(13,15),(14,16)]:
        e,q=pose[elbow],pose[wrist];dy=q[1]-e[1]
        if dy<torso*.2 or abs(q[0]-e[0])>dy*.5:continue
        start=max(0,int(np.ceil(e[1])));end=min(h,int(np.floor(q[1])))
        for y in range(start,end):
            cx=e[0]+(q[0]-e[0])*(y-e[1])/dy
            original=[(l,r) for l,r in row_runs(reference[y,:,3]>127) if l<=cx<=r]
            if len(original)!=1:continue
            sl,sr=original[0]
            # A joined torso/arm silhouette is ambiguous, not a sleeve target.
            if sr-sl>torso*.32:continue
            candidates=[(l,r) for l,r in row_runs(cloth[y]>127)
                        if l-limit<=cx<=r+limit and r-l<torso*.4]
            if len(candidates)!=1:continue
            l,r=candidates[0];width=r-l
            if width<8:continue
            left=max(0,l-sl+2);right=max(0,sr-r+2)
            # Do not turn a short sleeve into a long sleeve, extend a large gap,
            # or use a previous generated garment to infer the original body.
            if not left+right or max(left,right)>limit or (left+right)/width>.22:continue
            exposed=(reference[y,:,3]>127)&(cloth[y]<128)&(original_cloth[y]<128)
            if not np.any(exposed[max(0,sl):min(w,sr+1)]):continue
            # Fade the displacement at the elbow and stop before the hand.
            taper=min(1.,(y-start)/max(1,torso*.04),(end-1-y)/max(1,torso*.04))
            nl=max(0,int(np.floor(l-left*max(0,taper))))
            nr=min(w-1,int(np.ceil(r+right*max(0,taper))))
            if nl==l and nr==r:continue
            x=np.linspace(l,r,nr-nl+1).astype(np.float32)[None,:]
            pixels=result[y:y+1].astype(np.float32)
            pixels[:,:,:3]*=pixels[:,:,3:4]/255
            sampled=cv2.remap(pixels,x,np.zeros_like(x),cv2.INTER_LINEAR)
            np.divide(sampled[:,:,:3],sampled[:,:,3:4]/255,out=sampled[:,:,:3],where=sampled[:,:,3:4]>0)
            result[y,nl:nr+1]=np.uint8(np.round(np.clip(sampled[0],0,255)))
            cloth[y,nl:nr+1]=255
    return result,cloth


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

    def protect(self,source_data,result_data,reference_data=None):
        source,result=decode(source_data),decode(result_data)
        if source.shape!=result.shape:raise ValueError('edit_region_canvas_mismatch')
        reference_data=source_data if reference_data is None else reference_data
        reference=decode(reference_data)
        if reference.shape!=source.shape:raise ValueError('edit_region_canvas_mismatch')
        a,b=self.mask(source),self.mask(result)
        original_cloth=a if reference_data==source_data else self.mask(reference)
        # Include the old fabric's antialiased fringe, otherwise a thin outline
        # of the original shirt can remain around the new garment.
        a=cv2.dilate(a,np.ones((7,7),np.uint8))
        if getattr(self,'body_guard',None) is not None:
            s=self.body_guard.locate(reference_data)
            # Clothing changes shift estimated joints; warping fabric from that
            # delta introduced cuff tears. Keep the aligned fabric unwarped.
            # Clothing parser occasionally labels lower-body shadows as upper
            # wear; do not let these fragments edit trousers or feet.
            torso=np.linalg.norm((s[11]+s[12]-s[23]-s[24])/2)
            bottom=int(max(s[23,1],s[24,1])+.18*torso)
            a[bottom:]=0;b[bottom:]=0
            # The semantic neckline supplies the top boundary. A horizontal
            # shoulder-relative cut sliced through raised collars.
            result,b=cover_forearm_edges(reference,result,b,original_cloth,s)
        # The union also clears old fabric where the new silhouette is smaller.
        hard=np.uint8((np.maximum(a,b)>127)*255)

        # Feather inward only. Every pixel outside the clothing mask is exact.
        weight=np.minimum(cv2.distanceTransform(hard,cv2.DIST_L2,5)/2,1)[:,:,None]
        sa=source[:,:,3:4].astype(float)/255;ra=result[:,:,3:4].astype(float)/255
        alpha=sa*(1-weight)+ra*weight
        rgb=source[:,:,:3]*sa*(1-weight)+result[:,:,:3]*ra*weight
        np.divide(rgb,alpha,out=rgb,where=alpha>0)
        out=np.uint8(np.round(np.clip(np.concatenate([rgb,alpha*255],axis=2),0,255)))
        out[hard==0]=source[hard==0]
        buf=io.BytesIO();Image.fromarray(out).save(buf,format='PNG');return buf.getvalue()
