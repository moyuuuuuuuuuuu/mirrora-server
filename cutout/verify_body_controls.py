"""Reproducible known-truth controls; never edits guard thresholds or results.

Run with the cutout environment and a transparent fixed-base fixture:
python verify_body_controls.py display.png --mask source-cache.npz --output /out
"""
import argparse,io,json
from pathlib import Path
import cv2
import numpy as np
from PIL import Image
from body_guard import BodyGuard,compare,diagnostic_report
from face_guard import decode

def encoded(a):
    b=io.BytesIO();Image.fromarray(a).save(b,format='PNG');return b.getvalue()

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument('source');p.add_argument('--mask',required=True);p.add_argument('--output',required=True);args=p.parse_args()
    out=Path(args.output);out.mkdir(parents=True,exist_ok=True)
    source=Path(args.source).read_bytes();a=decode(source);h,w=a.shape[:2]
    mask=np.load(args.mask)['source_mask']>127
    if mask.shape!=a.shape[:2]:raise ValueError('mask canvas mismatch')
    cases=[('identical','no_geometry_change',a)]
    for name,tint in [('navy',[.24,.32,.45]),('gray',[.65,.65,.65])]:
        b=a.copy();luma=np.mean(a[:,:,:3],axis=2)
        for c in range(3):b[:,:,c][mask]=np.uint8(np.clip(luma[mask]*tint[c],0,255))
        assert np.array_equal(b[:,:,3],a[:,:,3])
        assert np.array_equal(b[~mask],a[~mask])
        cases.append((name+'_color_only','no_geometry_change',b))
    yy,xx=np.mgrid[:h,:w].astype(np.float32)
    for name,center_y,radius in [('hips_widened_22pct',h*.5,h*.18),('shoulders_widened_22pct',h*.235,h*.12)]:
        scale=1+.22*np.clip(1-np.abs(yy-center_y)/radius,0,1)
        b=cv2.remap(a,(xx-w/2)/scale+w/2,yy,cv2.INTER_LINEAR,borderMode=cv2.BORDER_CONSTANT)
        cases.append((name,'known_geometry_change',b))
    # Same canvas and head, deliberately shorten the lower legs by 18%.
    start=h*.64
    sy=np.where(yy>start,start+(yy-start)/.82,yy).astype(np.float32)
    cases.append(('legs_shortened_18pct','known_geometry_change',cv2.remap(a,xx,sy,cv2.INTER_LINEAR,borderMode=cv2.BORDER_CONSTANT)))
    g=BodyGuard();s=g.locate(source);results=[]
    for name,truth,im in cases:
        data=encoded(im);(out/(name+'.png')).write_bytes(data)
        try:
            r=g.locate(data);report=diagnostic_report(a,im,s,r)
            try:compare(s,r);decision='accepted'
            except ValueError as e:decision=str(e)
        except ValueError as e:report={};decision=str(e)
        report.update({'case':name,'ground_truth':truth,'decision':decision})
        (out/(name+'.json')).write_text(json.dumps(report,indent=2,allow_nan=False))
        row={k:report[k] for k in ['case','ground_truth','decision']};results.append(row);print(json.dumps(row),flush=True)
    (out/'summary.json').write_text(json.dumps(results,indent=2))

if __name__=='__main__':main()
