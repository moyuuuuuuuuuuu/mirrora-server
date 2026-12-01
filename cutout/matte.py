"""Human-gated soft matte; remove disconnected background without a box dilation."""
import cv2
import io,json,math
import numpy as np
from PIL import Image,PngImagePlugin

BACKGROUND_HINT='mirrora_background_v1'

def estimate_background_hint(source,mask=None):
    rgba=np.array(source.convert('RGBA'));h,w=rgba.shape[:2]
    border=np.zeros((h,w),bool);border[:max(2,int(h*.04))]=True
    border[:int(h*.9),:max(2,int(w*.02))]=True;border[:int(h*.9),-max(2,int(w*.02)):]=True
    border&=rgba[:,:,3]>250
    if mask is not None:border&=mask<2
    samples=rgba[:,:,:3][border].astype(float)
    if len(samples)<32:return None
    median=np.median(samples,axis=0);spread=float(np.percentile(abs(samples-median),95,axis=0).max())
    if spread>12:return None
    return {'rgb':median.tolist(),'tolerance':max(4,min(15,math.ceil(spread)+3))}

def background_hint(data):
    with Image.open(io.BytesIO(data)) as im:value=im.info.get(BACKGROUND_HINT)
    if not isinstance(value,str) or len(value)>256:return None
    try:
        hint=json.loads(value);rgb=np.asarray(hint['rgb'],dtype=float);tolerance=float(hint['tolerance'])
        if rgb.shape!=(3,) or not np.all(np.isfinite(rgb)) or np.any(rgb<0) or np.any(rgb>255) or not 4<=tolerance<=15:return None
        return {'rgb':rgb.tolist(),'tolerance':tolerance}
    except (ValueError,TypeError,KeyError):return None

def png_options(hint):
    if hint is None:return {}
    info=PngImagePlugin.PngInfo();info.add_text(BACKGROUND_HINT,json.dumps(hint,separators=(',',':')))
    return {'pnginfo':info}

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


def defringe_uniform_background(source,result,mask,hint,max_donor_distance=4,max_edge_distance=2.1):
    """Resolve a two-pixel uncertain edge from original observed RGB.

    Matting can leave almost opaque old-background pixels beside dark fabric.
    Use a nearby confident foreground and a measured uniform background only
    when the observed color lies on their alpha-compositing line. Never erode
    by color alone, touch confident texture, or guess low-contrast pale fabric.
    """
    if hint is None:return result
    rgba=np.array(result);observed=np.array(source.convert('RGB'),dtype=np.float32)
    if observed.shape!=rgba[:,:,:3].shape or mask.shape!=rgba.shape[:2]:raise ValueError('matte_canvas_mismatch')
    alpha=rgba[:,:,3];core=(mask>=250)&(alpha>=250)
    if not np.any(core):return result
    edge_distance=cv2.distanceTransform(np.uint8(alpha>0),cv2.DIST_L2,5)
    donor_distance,labels=cv2.distanceTransformWithLabels(np.uint8(~core),cv2.DIST_L2,5,labelType=cv2.DIST_LABEL_PIXEL)
    candidate=(alpha>0)&(mask>1)&(mask<250)&(edge_distance<=max_edge_distance)&(donor_distance<=max_donor_distance)
    if not np.any(candidate):return result
    table=np.zeros((int(labels.max())+1,3),np.float32);table[labels[core]]=observed[core]
    foreground=table[labels[candidate]];background=np.asarray(hint['rgb'],np.float32)
    vector=foreground-background;contrast=np.sum(vector*vector,axis=1)
    color=observed[candidate]
    estimate=np.clip(np.sum((color-background)*vector,axis=1)/np.maximum(contrast,1),0,1)
    residual=np.max(abs(color-(background+estimate[:,None]*vector)),axis=1)
    selected=(contrast>60**2)&(residual<=2*hint['tolerance'])&(estimate<alpha[candidate]/255-.05)
    if not np.any(selected):return result
    y,x=np.nonzero(candidate);y,x=y[selected],x[selected];coverage=estimate[selected]
    # Recover straight foreground RGB once from the actual raw image, rather
    # than applying a second foreground unmix to already-unmixed cutout RGB.
    recovered=(color[selected]-(1-coverage[:,None])*background)/np.maximum(coverage[:,None],.05)
    recovered[coverage<.05]=foreground[selected][coverage<.05]
    rgba[y,x,:3]=np.uint8(np.round(np.clip(recovered,0,255)))
    rgba[y,x,3]=np.uint8(np.round(coverage*255));rgba[rgba[:,:,3]==0,:3]=0
    return Image.fromarray(rgba,'RGBA')
