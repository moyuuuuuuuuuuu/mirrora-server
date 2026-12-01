"""Pixel evidence in a shared canvas, independent of result pose estimates.

An upper-body silhouette includes clothing: it is not anatomical ground truth.
This module never aligns, resizes, substitutes landmarks, or accepts a result.
"""
import numpy as np


def visible_geometry(source, result, source_pose):
    if source.shape != result.shape:
        return {'same_canvas': False, 'assessment': 'unaligned_not_measured'}
    h,w=source.shape[:2]
    shoulders=(source_pose[11]+source_pose[12])/2
    hips=(source_pose[23]+source_pose[24])/2
    torso=float(np.linalg.norm(shoulders-hips))
    if not np.isfinite(torso) or torso < 30:
        raise ValueError('body_not_clear')
    # Source-only bounds: result drift cannot move the area being measured.
    lower=int(np.ceil(max(source_pose[23,1],source_pose[24,1])+.3*torso))
    knee=int(np.floor(min(source_pose[25,1],source_pose[26,1])))
    bounds=[('upper_clothed',int(np.floor(min(source_pose[11,1],source_pose[12,1]))),lower),
            ('lower_visible',lower,h),('below_knees',knee,h)]
    rows=[]
    for name,start,end in bounds:
        start=max(0,min(h,start));end=max(start,min(h,end))
        a,b=source[start:end],result[start:end]
        sa,sb=a[:,:,3]>127,b[:,:,3]>127
        union=sa|sb
        n=int(np.count_nonzero(union))
        row={'region':name,'bounds':[0,start,w,end],
             'interpretation':'clothing_outline_not_anatomy' if name=='upper_clothed' else 'visible_pixels_not_hidden_anatomy',
             'rgba_changed_pixels':int(np.count_nonzero(np.any(a!=b,axis=2))),
             'alpha_changed_pixels':int(np.count_nonzero(a[:,:,3]!=b[:,:,3])),
             'silhouette_changed_pixels':int(np.count_nonzero(sa!=sb)),
             'silhouette_iou':float(np.count_nonzero(sa&sb)/n) if n else None}
        # Each scanline is kept at its original y; no fitting can erase shortening.
        edge_delta=[];width_delta=[]
        for aa,bb in zip(sa,sb):
            ax=np.flatnonzero(aa);bx=np.flatnonzero(bb)
            if len(ax) and len(bx):
                edge_delta.extend([int(bx[0])-int(ax[0]),int(bx[-1])-int(ax[-1])])
                width_delta.append((int(bx[-1])-int(bx[0])+1)/(int(ax[-1])-int(ax[0])+1)-1)
        row['edge_displacement_max_px']=max(map(abs,edge_delta),default=None)
        row['row_span_change_max']=max(map(abs,width_delta),default=None)
        ay=np.flatnonzero(sa.any(axis=1));by=np.flatnonzero(sb.any(axis=1))
        row['bottom_delta_px']=int(by[-1])-int(ay[-1]) if len(ay) and len(by) else None
        rows.append(row)
    return {'same_canvas':True,'assessment':'independent_pixel_evidence_not_acceptance',
            'rgba_exact':bool(np.array_equal(source,result)),
            'source_torso_px':torso,'regions':rows}
