"""Human-gated soft matte; remove disconnected background without a box dilation."""
import cv2
import numpy as np
from PIL import Image

def retain_person(mask):
    count, labels, stats, _ = cv2.connectedComponentsWithStats((mask>128).astype(np.uint8),8)
    if count<=1:
        raise ValueError('person_missing')
    main=1+np.argmax(stats[1:,cv2.CC_STAT_AREA])
    region=(labels==main).astype(np.uint8)
    # Preserve nearby soft edge/hair pixels, not detached room details.
    distance=cv2.distanceTransform(1-region,cv2.DIST_L2,5)
    return np.where(distance<=4,mask,0).astype(np.uint8)

def person_mask(human,detail):
    human=retain_person(human)
    # A small, soft semantic support keeps clothing/hair edges while excluding
    # furniture mistakenly included by generic object segmentation.
    gate=cv2.dilate(human,cv2.getStructuringElement(cv2.MORPH_ELLIPSE,(5,5)))
    gate=cv2.GaussianBlur(gate,(5,5),.9)
    return np.minimum(gate,detail)

def guided_edges(mask,source):
    guide=np.asarray(source.convert('RGB'),dtype=np.float32)/255
    refined=cv2.ximgproc.guidedFilter(guide,mask.astype(np.float32)/255,6,.0001)
    refined=np.uint8(np.round(np.clip(refined,0,1)*255))
    # Refinement is confined to the uncertain contour, not the person's texture.
    refined[mask==0]=0
    return refined

def clean_matte(result,mask):
    rgba=np.array(result)
    alpha=retain_person(rgba[:,:,3])
    alpha[mask<2]=0
    rgba[:,:,3]=alpha
    # Hidden RGB must not retain a rectangular piece of the old background.
    rgba[alpha==0,:3]=0
    return Image.fromarray(rgba,'RGBA')
