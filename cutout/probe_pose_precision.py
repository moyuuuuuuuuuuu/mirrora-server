"""One stateless pose model for every case; diagnostic only, no fallbacks.

Identical original canvas, preprocessing, confidence checks and comparison
functions. Records the model hash so model changes cannot hide as a new view.
"""
import argparse,hashlib,json,os
from pathlib import Path
from body_guard import BodyGuard,compare,compare_fixed_canvas,diagnostic_report,DEFAULT_POSE_MODEL
from face_guard import decode

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument('--source',required=True);p.add_argument('--cases',nargs='+',required=True);p.add_argument('--output',required=True)
    args=p.parse_args();root=Path(args.output);root.mkdir(parents=True,exist_ok=True)
    model=Path(os.getenv('POSE_MODEL',DEFAULT_POSE_MODEL))
    guard=BodyGuard()
    metadata={'production_changed':False,'generation_calls':0,'mode':'IMAGE','model_sha256':guard.model_sha256,'eligibility_model_sha256':hashlib.sha256(model.read_bytes()).hexdigest(),'confidence':.65,'coordinate_transform':'fixed_official_model_input_affine_reversed_to_original_canvas','rows':[]}
    data=Path(args.source).read_bytes();source=decode(data);a=guard.locate(data)
    metadata['source_joints']=a.tolist()
    for index,file in enumerate(args.cases):
        raw=Path(file).read_bytes();result=decode(raw);row={'file':file,'sha256':hashlib.sha256(raw).hexdigest()}
        try:
            b=guard.locate(raw);report=diagnostic_report(source,result,a,b)
            for name,fn in [('full',compare),('upper_fixed_canvas',compare_fixed_canvas)]:
                try:fn(a,b);row[name]='accepted'
                except ValueError as e:row[name]=str(e)
            row.update(max_fixed_length=max(abs(v) for v in report['fixed_canvas_length_change']),max_normalized_length=max(abs(v) for v in report['normalized_length_change']),max_fixed_joint=max(report['fixed_canvas_joint_displacement']),head_ratio_change=report['head_ratio_change'])
            (root/f'case-{index+1}-report.json').write_text(json.dumps(report,indent=2,allow_nan=False))
        except ValueError as e:row['detection_error']=str(e)
        metadata['rows'].append(row);print(json.dumps(row),flush=True)
        (root/'probe.json').write_text(json.dumps(metadata,indent=2))

if __name__=='__main__':main()
