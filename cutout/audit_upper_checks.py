"""Replay retained artifacts through the fixed-canvas upper check, no generation."""
import argparse,json
from pathlib import Path
from body_guard import BodyGuard,compare,compare_fixed_canvas,diagnostic_report
from face_guard import decode

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('source');parser.add_argument('results',nargs='+');parser.add_argument('--output',required=True)
    args=parser.parse_args();source=Path(args.source).read_bytes();guard=BodyGuard()
    a=guard.locate(source);rows=[]
    for file in args.results:
        data=Path(file).read_bytes();row={'file':file}
        try:
            b=guard.locate(data)
            report=diagnostic_report(decode(source),decode(data),a,b)
            for name,fn in [('generic_torso_frame',compare),('fixed_canvas_geometry',compare_fixed_canvas)]:
                try:fn(a,b);row[name]='accepted'
                except ValueError as e:row[name]=str(e)
            row['evidence']=report['visible_geometry']
            try:guard.check(source,data,upper=True);row['upper_check']='accepted'
            except ValueError as e:row['upper_check']=str(e)
        except ValueError as e:row['upper_check']=str(e)
        rows.append(row);print(json.dumps({k:v for k,v in row.items() if k!='evidence'}),flush=True)
    target=Path(args.output);target.parent.mkdir(parents=True,exist_ok=True)
    target.write_text(json.dumps(rows,indent=2,allow_nan=False),encoding='utf-8')

if __name__=='__main__':main()
