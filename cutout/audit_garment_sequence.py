"""Audit actual local sequence artifacts without changing job decisions."""
import argparse,hashlib,json,io
from pathlib import Path
import cv2,numpy as np
from PIL import Image,ImageDraw
from body_guard import BodyGuard,compare,diagnostic_report
from face_guard import FaceGuard,decode,OVAL

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--run',required=True);parser.add_argument('--diagnostics',required=True)
    parser.add_argument('--upper',action='store_true',help='Audit explicit fixed-canvas upper-edit jobs')
    args=parser.parse_args();out=Path(args.run);diag=Path(args.diagnostics)
    manifest=json.loads((out/'results.json').read_text());source=(out/'display.png').read_bytes();a=decode(source)
    guard=BodyGuard();sp=guard.locate(source);fp,_=guard.face_guard.locate(a)
    face=np.zeros(a.shape[:2],np.uint8);cv2.fillConvexPoly(face,np.round(fp[OVAL]).astype(np.int32),1)
    lower=int(max(sp[23,1],sp[24,1])+.3*np.linalg.norm((sp[11]+sp[12]-sp[23]-sp[24])/2))
    rows=[];images=[('BASE',a)];raws=[('BASE',a)]
    for job in manifest['attempts']:
        root=diag/job['id'];row={'id':job['id'],'round':job['round'],'api_status':job['status'],'api_error':job.get('error'),'parent':job['parent'],'pose_model_sha256':guard.model_sha256,'head_model_sha256':guard.head_model_sha256,'artifacts':[]}
        preserved=source
        if args.upper and job.get('parent'):
            # Parent supplies existing clothes only; all anatomy remains base.
            # Missing parent evidence must fail the audit, never fall back.
            preserved=(diag/job['parent']/'body.png').read_bytes()
        for file in sorted(root.glob('*')):
            if file.suffix not in ['.png','.jpg','.webp','.json','.txt']:continue
            data=file.read_bytes();row['artifacts'].append({'name':file.name,'bytes':len(data),'sha256':hashlib.sha256(data).hexdigest()})
        raw=next((root/n for n in ['raw.png','raw.jpg','raw.webp'] if (root/n).exists()),None)
        if raw:raws.append((f"ROUND {job['round']} RAW",decode(raw.read_bytes())))
        final=next((root/n for n in ['body.png','region.png','face.png','cutout.png'] if (root/n).exists()),None)
        if final:
            data=final.read_bytes();b=decode(data);row['last_image_stage']=final.name
            images.append((f"ROUND {job['round']} {job['status'].upper()}",b))
            if b.shape==a.shape:
                row['face_rgba_exact']=bool(np.array_equal(a[face>0],b[face>0]))
                row['lower_region_y']=lower;row['lower_rgba_exact']=bool(np.array_equal(a[lower:],b[lower:]))
                if args.upper:row['preserved_lower_rgba_exact']=bool(np.array_equal(decode(preserved)[lower:],b[lower:]))
            try:
                rp=guard.locate(data);report=diagnostic_report(a,b,sp,rp)
                try:
                    if args.upper:guard.check(source,data,upper=True,preserved=preserved)
                    else:compare(sp,rp)
                    row['offline_decision']='accepted'
                except ValueError as e:row['offline_decision']=str(e)
                row['measurement_frame']='fixed_source_canvas' if args.upper else 'independent_torso_normalization'
                lengths=report['fixed_canvas_length_change'] if args.upper else report['normalized_length_change']
                displacements=report['fixed_canvas_joint_displacement'] if args.upper else report['normalized_joint_displacement']
                row['max_ratio_pct']=max(abs(x) for x in lengths if x is not None)*100
                row['max_joint_pct']=max(displacements)*100
                row['unchanged_segments_with_drift']=[v['joints'] for v in report['segment_evidence'] if v['estimator_drift_in_unchanged_segment']]
                (out/f"round-{job['round']}-audit.json").write_text(json.dumps(report,indent=2,allow_nan=False))
            except ValueError as e:row['offline_decision']=str(e)
        rows.append(row)
    (out/'audit.json').write_text(json.dumps(rows,indent=2,allow_nan=False))
    for name,items in [('comparison.jpg',images),('raw-comparison.jpg',raws)]:
        canvas=Image.new('RGB',(260*len(items),850),(238,235,229));draw=ImageDraw.Draw(canvas)
        for i,(label,array) in enumerate(items):
            im=Image.fromarray(array);im.thumbnail((250,780));canvas.paste(im,(260*i+(260-im.width)//2,50),im)
            draw.text((260*i+10,15),label,fill='black')
        canvas.save(out/name,quality=93)
    print(json.dumps([{k:v for k,v in row.items() if k!='artifacts'} for row in rows],indent=2))

if __name__=='__main__':main()
