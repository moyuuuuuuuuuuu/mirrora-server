"""Local garment segmentation and exact preservation, never image generation."""
import io
import cv2
import numpy as np
from PIL import Image
from face_guard import decode
from matte import background_hint,defringe_uniform_background


def clothing_probability(logits, size, full=False, lower=False):
    """Resize probabilities, never interpolated categorical label numbers."""
    scores=np.asarray(logits,dtype=np.float32)
    if scores.ndim!=4 or scores.shape[0]!=1 or scores.shape[1]!=4 or not np.all(np.isfinite(scores)):
        raise ValueError('garment_region_not_clear')
    scores=scores-scores.max(axis=1,keepdims=True)
    exp=np.exp(scores)
    if full and lower:raise ValueError('garment_region_not_clear')
    probability=(exp[0,1:].sum(axis=0) if full else exp[0,2] if lower else exp[0,1])/exp.sum(axis=1)[0]
    return cv2.resize(probability,size,interpolation=cv2.INTER_LINEAR)


def upper_probability(logits,size):
    return clothing_probability(logits,size)


def refine_cloth_probability(probability, rgb, alpha):
    # High-resolution RGB guides only the semantic boundary; it cannot add a
    # garment component far away from the model's upper-clothing evidence.
    count,labels,stats,_=cv2.connectedComponentsWithStats(np.uint8(probability>.5),8)
    if count<=1:raise ValueError('garment_region_not_clear')
    main=1+int(np.argmax(stats[1:,cv2.CC_STAT_AREA]))
    support=cv2.dilate(np.uint8(labels==main),np.ones((7,7),np.uint8))
    soft=cv2.ximgproc.guidedFilter(rgb.astype(np.float32)/255,probability.astype(np.float32),4,.001)
    mask=np.uint8(np.round(np.clip(soft,0,1)*255))
    return np.where((support>0)&(alpha>32),mask,0).astype(np.uint8)


def row_runs(row):
    edges=np.diff(np.r_[False,row,False].astype(np.int8))
    return list(zip(np.flatnonzero(edges==1),np.flatnonzero(edges==-1)-1))


def inner_background_seeds(result,cloth,reference,hint,editable_cloth=None):
    """Known original air gaps between two contrasting fabric edges.

    Semantics alone miss the shadowed background between a sleeve and torso.
    Require original empty space, uncertain semantics, nearby opaque fabric on
    BOTH sides, strong color separation, and original visible person pixels on
    both sides of the gap. Do not require an opening to the outer background:
    a jacket's hem can close a real air gap under the arm. Original foreground
    highlights and low-contrast pale fabrics cannot become background seeds.
    This supplies matting seeds only, never changes the clothing edit region.
    """
    air=reference[:,:,3]<2
    # Removing a wider old sleeve can expose new air inside its old silhouette.
    # Only explicit old-clothing evidence permits this; skin is still a veto.
    if editable_cloth is not None:air|=editable_cloth>127
    candidates=air&(cloth>0)&(cloth<240)&(result[:,:,3]>32)
    seeds=np.zeros(cloth.shape,bool);rgb=result[:,:,:3].astype(float)
    bg=np.asarray(hint['rgb']);h,w=cloth.shape
    confident=(cloth>240)&(result[:,:,3]>245)
    reach=max(12,min(48,round(w*.06)))
    for y in np.flatnonzero(candidates.any(axis=1)):
        original=np.flatnonzero(reference[y,:,3]>127)
        if len(original)<2:continue
        for x in np.flatnonzero(candidates[y]):
            if not original[0]<x<original[-1]:continue
            left=np.flatnonzero(confident[y,max(0,x-reach):x])
            right=np.flatnonzero(confident[y,x+1:min(w,x+reach+1)])
            if not len(left) or not len(right):continue
            l=max(0,x-reach)+left[-1];r=x+1+right[0]
            foreground=min(np.linalg.norm(rgb[y,x]-rgb[y,l]),np.linalg.norm(rgb[y,x]-rgb[y,r]))
            if foreground>60 and np.linalg.norm(rgb[y,x]-bg)*3<foreground:seeds[y,x]=True
    return seeds


def refine_generated_cloth(result, cloth, reference, hint=None,editable_cloth=None):
    """Resolve uncertain garment edges with image matting, not a binary mask.

    The semantic 50% boundary already used for clothing supplies background
    seeds; confident clothing supplies foreground seeds. Only generated pixels
    outside the immutable person's silhouette use the recovered foreground RGB
    and alpha. Original skin/face pixels are not recolored or eroded here.
    """
    # Semantics alone cannot tell a fold/pocket from background. Only refine
    # when raw-generation background measurements corroborate the candidate.
    if hint is None:return result,cloth
    if not np.any(cloth>240) or not np.any(cloth<128):
        raise ValueError('garment_region_not_clear')
    difference=result[:,:,:3].astype(float)-np.asarray(hint['rgb'])
    # Foreground unmixing in the preceding person cutout can brighten a missed
    # background gap. Match its chroma plus non-negative common brightness;
    # a darker fold in a beige garment must never qualify as that background.
    brightness=np.median(difference,axis=2)
    distance=np.max(abs(difference-brightness[:,:,None]),axis=2)
    corridors=inner_background_seeds(result,cloth,reference,hint,editable_cloth)
    candidates=(reference[:,:,3]<2)&(cloth<240)&(cloth>0)&(distance<=hint['tolerance'])&(brightness>=-hint['tolerance'])&(result[:,:,3]>0)
    candidates|=corridors
    if not np.any(candidates):return result,cloth
    from rembg.bg import alpha_matting_cutout
    trimap=cloth.copy();trimap[corridors]=0
    # rembg passes structure=None to SciPy when given 0, which STILL erodes
    # by the default cross. A 1x1 structure really preserves thin air seeds.
    matte=np.array(alpha_matting_cutout(Image.fromarray(result),Image.fromarray(trimap),240,128,1))
    refined=np.minimum(matte[:,:,3],result[:,:,3])
    # Keep explicit background trimap constraints exact after quantization.
    refined[corridors]=0
    output=result.copy()
    # Keep opaque fabric RGB exact; foreground estimation is only necessary
    # on mixed pixels carrying a piece of the old background.
    # The semantic mask remains authoritative for region/underlayer decisions.
    # Using matting alpha as a new clothing classifier can erase dark buttons
    # or expose trousers through an intact hem. Refine uncertain exterior
    # pixels only, never the garment's confident interior or the person's skin.
    # Similar foreground/background colors remain ambiguous; do not punch
    # holes into pale garments just because the semantic confidence is low.
    separation=np.max(abs(matte[:,:,:3].astype(float)-result[:,:,:3].astype(float)),axis=2)
    # A verified air seed can retain the same background RGB in the foreground
    # estimator even at alpha=0. Color-change magnitude must not veto the
    # corroborated transparency estimate and leave that white pixel opaque.
    mixed=candidates&(refined<255)&((separation>15)|corridors)
    output[mixed,:3]=matte[mixed,:3]
    output[mixed,3]=refined[mixed]
    output[output[:,:,3]==0,:3]=0
    # Recompose the existing straight-alpha cutout over its measured background
    # before resolving a newly exposed edge. Never unmix foreground RGB twice.
    # This reconstructed observation is approximate after matting/alignment;
    # only its four-pixel uncertain contour can change, not confident fabric.
    alpha=result[:,:,3:4].astype(np.float32)/255
    observed=np.uint8(np.round(np.clip(result[:,:,:3]*alpha+np.asarray(hint['rgb'])*(1-alpha),0,255)))
    output=np.array(defringe_uniform_background(Image.fromarray(observed),Image.fromarray(output),cloth,hint,max_donor_distance=12,max_edge_distance=4.1))
    return output,cloth


def recover_visible_underlayer(result, plate, old_cloth, new_cloth, plate_cloth, pose, exclude=None):
    """Copy known non-upper pixels exposed by removing old fabric.

    Plate is an explicit styling layer, not anatomy and not inferred content.
    Unknown/transparent areas and pixels still classified as upper wear are
    left untouched. Never moves, stretches or synthesizes person pixels.
    """
    if result.shape!=plate.shape:raise ValueError('edit_region_canvas_mismatch')
    torso=np.linalg.norm((pose[11]+pose[12]-pose[23]-pose[24])/2)
    top=max(0,int(min(pose[23,1],pose[24,1])-.25*torso))
    bottom=min(result.shape[0],int(max(pose[23,1],pose[24,1])+.30*torso))
    left=max(0,int(min(pose[23,0],pose[24,0])-.25*torso))
    right=min(result.shape[1],int(max(pose[23,0],pose[24,0])+.25*torso)+1)
    allowed=np.zeros(old_cloth.shape,bool);allowed[top:bottom,left:right]=True
    restore=allowed&(old_cloth>127)&(new_cloth<16)&(plate_cloth<16)&(plate[:,:,3]>245)
    if exclude is not None:restore&=~exclude
    out=result.copy();out[restore]=plate[restore]
    return out,restore


def harmonize_exposed_lower(result,plate,old_upper,new_upper,plate_lower,new_lower,pose,plate_upper=None):
    """Blend Coze's newly exposed fabric into the current trousers.

    Match measured unshadowed trouser color, and fade the removed coat's cast
    shadow in a bounded fabric band. Existing button/seam details stay protected.
    Only RGB changes inside the original upper-edit bounds; face, skin, alpha,
    coordinates and the independently protected lower region are untouched.
    Previously hidden fabric is generated content, never claimed as original.
    """
    if result.shape!=plate.shape:raise ValueError('edit_region_canvas_mismatch')
    torso=np.linalg.norm((pose[11]+pose[12]-pose[23]-pose[24])/2)
    h,w=result.shape[:2]
    top=max(0,int(min(pose[23,1],pose[24,1])-.35*torso))
    bottom=min(h,int(max(pose[23,1],pose[24,1])+.30*torso))
    left=max(0,int(min(pose[23,0],pose[24,0])-.25*torso))
    right=min(w,int(max(pose[23,0],pose[24,0])+.25*torso)+1)
    allowed=np.zeros((h,w),bool);allowed[top:bottom,left:right]=True
    exposed=allowed&(old_upper>127)&(new_upper<128)&(new_lower>240)&(result[:,:,3]>245)
    if not np.any(exposed):return result,exposed
    plate_upper=old_upper if plate_upper is None else plate_upper
    # A high lower-class score at the old coat/shirt rim can still contain its
    # mixed edge or shadow. It must not become a preserved button/seam anchor.
    # Use the same three-pixel upper fringe guard as the clothing composite.
    upper_fringe=cv2.dilate(plate_upper,np.ones((7,7),np.uint8))
    current=(plate_lower>240)&(upper_fringe<16)&(new_upper<128)&(new_lower>240)&(plate[:,:,3]>245)&(result[:,:,3]>245)
    patch=exposed&(plate[:,:,3]>245)&~current
    if not np.any(patch):return result,patch
    radius=max(8,min(24,round(torso*.05)))
    distance=cv2.distanceTransform(np.uint8(~patch),cv2.DIST_L2,5)
    parent_detail=np.max(abs(plate[:,:,:3].astype(float)-cv2.medianBlur(plate[:,:,:3],9)),axis=2)>20
    generated_detail=np.max(abs(result[:,:,:3].astype(float)-cv2.medianBlur(result[:,:,:3],9)),axis=2)>20
    # The old coat's shadow/mixed rim is not an illumination donor. Use only
    # smooth, actually co-visible fabric farther away, excluding small details
    # whose generated location can differ slightly (buttons/stitched seams).
    donors=cv2.erode(np.uint8(current),np.ones((3,3),np.uint8)).astype(bool)
    donors&=(distance>=radius+3)&~parent_detail&~generated_detail
    difference=plate[:,:,:3].astype(np.float32)-result[:,:,:3]
    domain=cv2.dilate(np.uint8(new_lower>127),np.ones((7,7),np.uint8))>0
    _,labels=cv2.connectedComponents(np.uint8(domain),connectivity=4)
    needed=np.unique(labels[patch])
    if 0 in needed:raise ValueError('garment_region_not_clear')
    field=np.zeros((h,w,3),np.float32)
    for label in needed:
        valid=donors&(labels==label)
        if np.count_nonzero(valid)<32:raise ValueError('garment_region_not_clear')
        # One robust offset per material preserves generated folds without
        # transferring the old coat's spatial lighting pattern into the patch.
        field[labels==label]=np.median(difference[valid],axis=0)
    weight=np.clip(1-distance/radius,0,1);weight=weight*weight*(3-2*weight)
    fabric=(new_upper<128)&(new_lower>127)&(plate[:,:,3]>245)&(result[:,:,3]>245)
    # The new hem casts a different shadow on already visible trousers too.
    # RGB-only blending remains within the same bounded fabric-distance band.
    shadow_distance=cv2.distanceTransform(np.uint8(new_upper<128),cv2.DIST_L2,5)
    new_shadow=np.clip(1-shadow_distance/radius,0,1);new_shadow=new_shadow*new_shadow*(3-2*new_shadow)
    weight=np.maximum(weight,new_shadow)
    weight*=allowed&fabric
    # Restore stable current details rather than blend a slightly shifted second
    # generated button. The immediate old-coat shadow edge remains relightable.
    texture=current&parent_detail
    residual=plate[:,:,:3].astype(float)-cv2.medianBlur(plate[:,:,:3],9)
    gr=result[:,:,:3].astype(float)-cv2.medianBlur(result[:,:,:3],9)
    dark=cv2.dilate(np.uint8(np.mean(gr,axis=2)<-12),np.ones((7,7),np.uint8))>0
    light=cv2.dilate(np.uint8(np.mean(gr,axis=2)>12),np.ones((7,7),np.uint8))>0
    supported=((np.mean(residual,axis=2)<0)&dark)|((np.mean(residual,axis=2)>=0)&light)
    n,parts=cv2.connectedComponents(np.uint8(texture),8)
    original_texture=texture.copy()
    for part in range(1,n):
        region=parts==part
        if np.count_nonzero(region&supported)<np.count_nonzero(region)*.25:texture[region]=False
    unsupported=original_texture&~texture
    erase=cv2.GaussianBlur(cv2.dilate(np.uint8(unsupported),np.ones((9,9),np.uint8)).astype(float),(0,0),1.5)
    weight=np.maximum(weight,erase*(distance<radius)*allowed*fabric)
    # A long contour almost entirely following the removed coat is its old
    # cast-shadow edge, not a small button or a seam continuing down the pants.
    # Group short edge fragments for this distinction; no image pixel moves.
    grouped=cv2.morphologyEx(np.uint8(texture),cv2.MORPH_CLOSE,np.ones((15,15),np.uint8))
    count,groups,stats,_=cv2.connectedComponentsWithStats(grouped,8)
    for label in range(1,count):
        part=texture&(groups==label);area=np.count_nonzero(part)
        if area and max(stats[label,cv2.CC_STAT_WIDTH],stats[label,cv2.CC_STAT_HEIGHT])>torso*.2 and np.count_nonzero(part&(distance<radius+3))/area>.8:
            texture[part]=False
    details=current&(distance>=3)&(cv2.dilate(np.uint8(texture),np.ones((7,7),np.uint8))>0)
    detail_area=details
    paint=weight>0
    out=result.copy()
    corrected=np.clip(result[:,:,:3].astype(float)+field,0,255)
    out[paint,:3]=np.uint8(np.round(plate[paint,:3]*(1-weight[paint,None])+corrected[paint]*weight[paint,None]))
    detail_area&=paint
    # Keep corresponding button/seam texture at its old location, while letting
    # its diffuse lighting change. A hard RGB freeze leaves rectangular patches.
    parent_high=plate[:,:,:3].astype(float)-cv2.medianBlur(plate[:,:,:3],9)
    gen_high=result[:,:,:3].astype(float)-cv2.medianBlur(result[:,:,:3],9)
    out[detail_area,:3]=np.uint8(np.round(np.clip(out[detail_area,:3].astype(float)+weight[detail_area,None]*(parent_high[detail_area]-gen_high[detail_area]),0,255)))
    # The semantic split between upper/lower garments is uncertain at a hem,
    # while their combined clothing evidence is strong. Keep generated seam
    # RGB there; never blend the removed shirt into the new one.
    seam=allowed&(new_upper>=16)&(new_upper<240)&(new_lower>=16)&(new_lower<240)&(((new_upper.astype(int)+new_lower)>240)|(np.maximum(new_upper,new_lower)>127))&(result[:,:,3]>245)&(plate[:,:,3]>245)&(shadow_distance<radius)
    out[seam,:3]=result[seam,:3];paint|=seam
    return out,paint


def cover_forearm_edges(reference,result,cloth,original_cloth,pose):
    """Expand existing sleeve fabric over small exposed arm slivers.

    Only fabric is resampled, along its own scanline; no person pixels or joint
    positions move. Missing sleeves, large gaps and non-upright arm segments are not
    reconstructed. Those remain visible to the unchanged downstream checks.
    """
    h,w=cloth.shape
    torso=np.linalg.norm((pose[11]+pose[12]-pose[23]-pose[24])/2)
    limit=min(12.,torso*.035)
    result=result.copy();cloth=cloth.copy()
    for elbow,wrist,taper_top,taper_bottom in [(11,13,True,False),(13,15,False,True),(12,14,True,False),(14,16,False,True)]:
        e,q=pose[elbow],pose[wrist];dy=q[1]-e[1]
        if dy<torso*.2 or abs(q[0]-e[0])>dy*.5:continue
        start=max(0,int(np.ceil(e[1])));end=min(h,int(np.floor(q[1])))
        planned=[];extension=np.zeros((max(0,end-start),2),np.float32)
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
            if not left+right or max(left,right)>limit:continue
            # Keep the same expansion budget. A one-pixel semantic fluctuation
            # just above it must taper coverage, not skip one whole scanline.
            capacity=min(1.,int(width*.22)/(left+right))
            left*=capacity;right*=capacity
            exposed=(reference[y,:,3]>127)&(cloth[y]<128)&(original_cloth[y]<128)
            needs_cover=np.any(exposed[max(0,sl):min(w,sr+1)])
            # Join sleeve pieces continuously at the elbow. Fade at the shoulder
            # attachment and stop before the hand, not at the middle of a sleeve.
            taper=min(1.,(y-start)/max(1,torso*.04) if taper_top else 1.,
                      (end-1-y)/max(1,torso*.04) if taper_bottom else 1.)
            if needs_cover:extension[y-start]=[left*max(0,taper),right*max(0,taper)]
            planned.append((y,l,r,width))
        if not planned or not np.any(extension):continue
        # A one-row segmentation/skin sliver must not produce a horizontal
        # fabric spike. Continue the bounded sleeve coverage across neighboring
        # valid scanlines; anatomy, joints and hand pixels are never resampled.
        smooth=cv2.GaussianBlur(cv2.dilate(extension,np.ones((9,1),np.uint8)),(1,9),1.5)
        extension=np.maximum(extension,smooth)
        for y,l,r,width in planned:
            left,right=extension[y-start]
            if not left+right:continue
            capacity=min(1.,limit/max(left,right),int(width*.22)/(left+right))
            nl=max(0,l-int(np.floor(left*capacity+1e-5)))
            nr=min(w-1,r+int(np.floor(right*capacity+1e-5)))
            if nl==l and nr==r:continue
            x=np.linspace(l,r,nr-nl+1).astype(np.float32)[None,:]
            # A segmentation edge can still have mixed/transparent cutout RGB.
            # Stretching that fringe also stretches the old skin-colored seam.
            # Use only the same sleeve's nearby opaque fabric as edge donors;
            # do not synthesize a missing sleeve or borrow skin/body pixels.
            solid=np.flatnonzero((cloth[y,l:r+1]>240)&(result[y,l:r+1,3]>245))
            if not len(solid):continue
            inner_left=l+int(solid[0]);inner_right=l+int(solid[-1])
            if inner_left-l>limit or r-inner_right>limit:continue
            x=np.clip(x,inner_left,inner_right)
            pixels=result[y:y+1].astype(np.float32)
            pixels[:,:,:3]*=pixels[:,:,3:4]/255
            sampled=cv2.remap(pixels,x,np.zeros_like(x),cv2.INTER_LINEAR)
            np.divide(sampled[:,:,:3],sampled[:,:,3:4]/255,out=sampled[:,:,:3],where=sampled[:,:,3:4]>0)
            result[y,nl:nr+1]=np.uint8(np.round(np.clip(sampled[0],0,255)))
            cloth[y,nl:nr+1]=255
    return result,cloth


class GarmentGuard:
    def __init__(self,body_guard=None):
        from memory_sessions import new_cpu_session
        self.session=new_cpu_session('u2net_cloth_seg')
        self.body_guard=body_guard

    def mask(self,rgba):
        return self._mask(rgba,False)

    def mask_full(self,rgba):
        return self._mask(rgba,True)

    def lower_material(self,data,preserve_canvas=False):
        """Visible trousers only, cropped as a clothing reference, never a body.

        Hidden fabric cannot be recovered from the old coat's pixels. Supply
        the actual current lower garment to Coze instead of the base's trousers.
        This never replaces the immutable person/pose inputs or saved pixels.
        """
        rgba=decode(data);mask=self._mask(rgba,False,True)
        alpha=np.minimum(mask,rgba[:,:,3]);alpha[mask<128]=0
        material=rgba.copy();material[:,:,3]=alpha;material[alpha==0,:3]=0
        image=Image.fromarray(material);bounds=image.getchannel('A').getbbox()
        if bounds is None:raise ValueError('garment_region_not_clear')
        if preserve_canvas:
            # A styling plate keeps known trouser pixels in their actual frame.
            # No head/skin/upper layer, inferred anatomy, or hidden fabric.
            output=image
        else:
            image=image.crop(bounds)
            output=Image.new('RGBA',(image.width+24,image.height+24));output.paste(image,(12,12))
        buf=io.BytesIO();output.save(buf,format='PNG');return buf.getvalue()

    def _mask(self,rgba,full,lower=False):
        alpha=rgba[:,:,3:4].astype(np.float32)/255
        rgb=np.uint8(np.round(rgba[:,:,:3]*alpha+238*(1-alpha)))
        # rembg's generic cloth predict resizes integer class IDs before applying
        # its palette. Run the same bundled model, using softmax before resize.
        logits=self.session.inner_session.run(None,self.session.normalize(
            Image.fromarray(rgb),(0.485,0.456,0.406),(0.229,0.224,0.225),(768,768)))[0]
        probability=clothing_probability(logits,(rgba.shape[1],rgba.shape[0]),full,lower)
        mask=refine_cloth_probability(probability,rgb,rgba[:,:,3])
        if np.count_nonzero(mask>127)<rgba.shape[0]*rgba.shape[1]*.02:
            raise ValueError('garment_region_not_clear')
        return mask

    def refine_result(self,result,cloth,reference,hint,editable_cloth=None):
        return refine_generated_cloth(result,cloth,reference,hint,editable_cloth)

    def protect_full(self,source_data,result_data,reference_data):
        """Replace clothes, preserving parent hair/skin/shoes outside semantics.

        This is the same canvas, with no pose-dependent warp, silhouette fit or
        detector-guided transformation. The independent body check runs after.
        Full-body anatomy is never taken from the generated styling source.
        """
        source,result,reference=map(decode,(source_data,result_data,reference_data))
        if source.shape!=result.shape or source.shape!=reference.shape:
            raise ValueError('edit_region_canvas_mismatch')
        old,new=self.mask_full(source),self.mask_full(result)
        result,new=self.refine_result(result,new,reference,background_hint(result_data),old)
        old=cv2.dilate(old,np.ones((7,7),np.uint8))
        return composite_clothing(source,result,old,new)

    def protect(self,source_data,result_data,reference_data=None,underlayer_data=None):
        source,result=decode(source_data),decode(result_data)
        if source.shape!=result.shape:raise ValueError('edit_region_canvas_mismatch')
        reference_data=source_data if reference_data is None else reference_data
        reference=decode(reference_data)
        if reference.shape!=source.shape:raise ValueError('edit_region_canvas_mismatch')
        a,b=self.mask(source),self.mask(result)
        original_cloth=a if reference_data==source_data else self.mask(reference)
        result,b=self.refine_result(result,b,reference,background_hint(result_data),np.maximum(a,original_cloth))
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
            # Match the independently protected lower region. The former .18
            # cut crossed normal blazer hems and produced a straight splice.
            bottom=int(max(s[23,1],s[24,1])+.30*torso)
            # A coat extending into the protected legs is outside upper scope;
            # reject instead of cutting the requested garment at a hard line.
            if np.count_nonzero(b[bottom:]>127)>max(4,np.count_nonzero(b>127)*.002):
                raise ValueError('garment_region_not_clear')
            a[bottom:]=0;b[bottom:]=0
            # The semantic neckline supplies the top boundary. A horizontal
            # shoulder-relative cut sliced through raised collars.
            result,b=cover_forearm_edges(reference,result,b,original_cloth,s)
            if underlayer_data is not None:
                plate=decode(underlayer_data)
                plate_cloth=original_cloth if underlayer_data==reference_data else self.mask(plate)
                # Only a local RGB seam band may blend visible trouser fabric;
                # alpha, joints and the independently protected legs stay exact.
                plate_lower=self._mask(plate,False,True)
                generated_lower=self._mask(result,False,True)
                result,blend=harmonize_exposed_lower(result,plate,a,b,plate_lower,generated_lower,s,plate_cloth)
                result,_=recover_visible_underlayer(result,plate,a,b,plate_cloth,s,exclude=blend)
                a=np.maximum(a,np.uint8(blend)*255)
        # The union also clears old fabric where the new silhouette is smaller.
        return composite_clothing(source,result,a,b)


def composite_clothing(source,result,old,new):
    hard=np.uint8((np.maximum(old,new)>127)*255)
    # Feather inward only. Every pixel outside the clothing mask is exact.
    weight=np.minimum(cv2.distanceTransform(hard,cv2.DIST_L2,5)/2,1)[:,:,None]
    sa=source[:,:,3:4].astype(float)/255;ra=result[:,:,3:4].astype(float)/255
    alpha=sa*(1-weight)+ra*weight
    rgb=source[:,:,:3]*sa*(1-weight)+result[:,:,:3]*ra*weight
    np.divide(rgb,alpha,out=rgb,where=alpha>0)
    out=np.uint8(np.round(np.clip(np.concatenate([rgb,alpha*255],axis=2),0,255)))
    out[hard==0]=source[hard==0]
    buf=io.BytesIO();Image.fromarray(out).save(buf,format='PNG');return buf.getvalue()
