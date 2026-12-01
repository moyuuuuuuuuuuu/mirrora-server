"""Batch independent visible-geometry evidence for retained images."""
import argparse,json
from pathlib import Path
from body_guard import BodyGuard
from face_guard import decode
from visible_geometry import visible_geometry

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('source');p.add_argument('results',nargs='+');p.add_argument('--output',required=True)
    args=p.parse_args();data=Path(args.source).read_bytes();source=decode(data)
    pose=BodyGuard().locate(data);rows=[]
    for file in args.results:
        row={'file':str(file),'evidence':visible_geometry(source,decode(Path(file).read_bytes()),pose)}
        rows.append(row)
        print(json.dumps(row),flush=True)
    target=Path(args.output);target.parent.mkdir(parents=True,exist_ok=True)
    target.write_text(json.dumps(rows,indent=2,allow_nan=False),encoding='utf-8')

if __name__=='__main__':main()
