"""Offline audit of retained images. Does not change images or acceptance rules.

Example (in the cutout Python environment):
  python audit_body.py original.png candidate.png --output report.json
"""
import argparse
import json
from pathlib import Path
from body_guard import BodyGuard,compare,diagnostic_report
from face_guard import decode


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('source');parser.add_argument('result')
    parser.add_argument('--output',required=True)
    args=parser.parse_args()
    source=Path(args.source).read_bytes();result=Path(args.result).read_bytes()
    guard=BodyGuard()
    try:
        a,b=guard.locate(source),guard.locate(result)
        report=diagnostic_report(decode(source),decode(result),a,b)
        try:
            compare(a,b);report['outcome']='accepted'
        except ValueError as error:
            report['outcome']=str(error)
    except ValueError as error:
        report={'version':1,'outcome':str(error),'measurement_available':False}
    Path(args.output).write_text(json.dumps(report,indent=2,allow_nan=False),encoding='utf-8')
    print(report['outcome'])


if __name__=='__main__':main()
