"""Offline detector equivariance probe; never changes production decisions.

Padding and mirroring leave body geometry unchanged. Coordinates are mapped
back before applying the unchanged compare function. No best-view selection.
"""
import argparse, io, json
from pathlib import Path
import numpy as np
from PIL import Image
from body_guard import BodyGuard, compare, diagnostic_report
from face_guard import decode

PAIRS = [(1,4),(2,5),(3,6),(7,8),(9,10),(11,12),(13,14),
         (15,16),(17,18),(19,20),(21,22),(23,24),(25,26),
         (27,28),(29,30),(31,32)]

def locate_view(guard, rgba, margin, flip):
    h,w=rgba.shape[:2]
    pad=int(round(max(h,w)*margin))
    view=np.pad(rgba,((pad,pad),(pad,pad),(0,0)))
    if flip:view=view[:,::-1].copy()
    buf=io.BytesIO();Image.fromarray(view).save(buf,format='PNG')
    p=guard.locate(buf.getvalue())
    if flip:
        p[:,0]=view.shape[1]-1-p[:,0]
        for a,b in PAIRS:p[[a,b]]=p[[b,a]]
    return p-np.array([pad,pad])

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--source',required=True)
    parser.add_argument('--cases',nargs='+',required=True)
    parser.add_argument('--output',required=True)
    parser.add_argument('--grayscale',action='store_true',help='Same luminance transform for every input; no geometric change')
    parser.add_argument('--margins',nargs='+',type=float,default=[0,.05,.15])
    args=parser.parse_args();out=Path(args.output);out.mkdir(parents=True,exist_ok=True)
    source=decode(Path(args.source).read_bytes());guard=BodyGuard();rows=[]
    images=[(Path(p).parent.name+'/'+Path(p).stem,decode(Path(p).read_bytes())) for p in args.cases]
    if args.grayscale:
        def gray(rgba):
            result=rgba.copy()
            result[:,:,:3]=np.asarray(Image.fromarray(rgba[:,:,:3]).convert('L'))[:,:,None]
            return result
        source=gray(source);images=[(name,gray(image)) for name,image in images]
    for margin in args.margins:
        for flip in [False,True]:
            try:a=locate_view(guard,source,margin,flip)
            except ValueError as e:
                rows.append({'margin':margin,'flip':flip,'source_error':str(e)});continue
            for name,image in images:
                row={'case':name,'margin':margin,'flip':flip,'grayscale':args.grayscale}
                try:
                    b=locate_view(guard,image,margin,flip)
                    report=diagnostic_report(source,image,a,b)
                    try:compare(a,b);row['decision']='accepted'
                    except ValueError as e:row['decision']=str(e)
                    row['max_ratio_pct']=max(abs(v) for v in report['normalized_length_change'])*100
                    row['torso_change_pct']=report['torso_length_change']*100
                    row['source_joints']=a.tolist();row['result_joints']=b.tolist()
                except ValueError as e:row['decision']=str(e)
                rows.append(row)
                print(json.dumps({k:v for k,v in row.items() if not k.endswith('_joints')}),flush=True)
    (out/'probe.json').write_text(json.dumps(rows,indent=2,allow_nan=False))

if __name__=='__main__':main()
