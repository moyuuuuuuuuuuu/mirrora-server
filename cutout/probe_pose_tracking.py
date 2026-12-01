"""Diagnostic paired tracking, no production decisions or image transforms.

Each pair gets a new tracker, fixed original@0ms then candidate@33ms. Keep two
pose slots (no single-person smoothing) and all original confidence/gate limits.
Never choose between IMAGE/VIDEO outcomes, views, or timing to pass a sample.
"""
import argparse,json,os,hashlib
from pathlib import Path
import numpy as np
import mediapipe as mp
from body_guard import compare,compare_fixed_canvas,diagnostic_report,validate_landmarks,geometry,BodyGuard,JOINTS,DEFAULT_POSE_MODEL
from face_guard import decode


def locate_pair(source,result,num_poses=2):
    if source.shape!=result.shape:raise ValueError('body_pose_changed')
    options=mp.tasks.vision.PoseLandmarkerOptions(
        base_options=mp.tasks.BaseOptions(model_asset_path=os.getenv('POSE_MODEL',DEFAULT_POSE_MODEL)),
        running_mode=mp.tasks.vision.RunningMode.VIDEO,num_poses=num_poses,
        min_pose_detection_confidence=.65,min_pose_presence_confidence=.65,min_tracking_confidence=.65)
    points=[]
    with mp.tasks.vision.PoseLandmarker.create_from_options(options) as detector:
        for rgba,timestamp in [(source,0),(result,33)]:
            h,w=rgba.shape[:2];alpha=rgba[:,:,3:4].astype(np.float32)/255
            rgb=np.uint8(np.round(rgba[:,:,:3]*alpha+238*(1-alpha)))
            detected=detector.detect_for_video(mp.Image(image_format=mp.ImageFormat.SRGB,data=np.ascontiguousarray(rgb)),timestamp)
            if len(detected.pose_landmarks)!=1:raise ValueError('body_not_clear')
            landmarks=detected.pose_landmarks[0];validate_landmarks(landmarks)
            p=np.array([[v.x*w,v.y*h] for v in landmarks]);geometry(p);points.append(p)
    return points


def locate_unsmoothed_pair(source,result,validation):
    """Legacy public tracking API exposes smooth_landmarks=False explicitly.

    Tasks two-person count/presence/visibility validation still runs on both
    images; no confidence check is removed by this diagnostic comparison.
    """
    if source.shape!=result.shape:raise ValueError('body_pose_changed')
    points=[]
    with mp.solutions.pose.Pose(static_image_mode=False,model_complexity=1,smooth_landmarks=False,
                                enable_segmentation=False,smooth_segmentation=False,
                                min_detection_confidence=.65,min_tracking_confidence=.65) as detector:
        for rgba in (source,result):
            import io
            from PIL import Image
            buf=io.BytesIO();Image.fromarray(rgba).save(buf,format='PNG')
            validation.locate(buf.getvalue())
            h,w=rgba.shape[:2];alpha=rgba[:,:,3:4].astype(np.float32)/255
            rgb=np.uint8(np.round(rgba[:,:,:3]*alpha+238*(1-alpha)))
            detected=detector.process(np.ascontiguousarray(rgb))
            if detected.pose_landmarks is None:raise ValueError('body_not_clear')
            landmarks=detected.pose_landmarks.landmark
            if any(not .01<landmarks[i].x<.99 or not .01<landmarks[i].y<.99 for i in JOINTS):raise ValueError('body_frame_incomplete')
            if any(landmarks[i].visibility<.65 for i in JOINTS):raise ValueError('body_limbs_occluded')
            p=np.array([[v.x*w,v.y*h] for v in landmarks]);geometry(p);points.append(p)
    return points


def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument('--source',required=True);p.add_argument('--cases',nargs='+',required=True);p.add_argument('--output',required=True)
    p.add_argument('--single',action='store_true',help='Diagnostic single-person smoothing risk comparison; never a production fallback')
    p.add_argument('--legacy-unsmoothed',action='store_true',help='Diagnostic paired tracking with smoothing explicitly disabled, retaining Tasks validation')
    args=p.parse_args();root=Path(args.output);root.mkdir(parents=True,exist_ok=True)
    source=decode(Path(args.source).read_bytes());rows=[];validation=BodyGuard() if args.legacy_unsmoothed else None
    for index,file in enumerate(args.cases):
        data=Path(file).read_bytes();result=decode(data)
        row={'file':file,'sha256':hashlib.sha256(data).hexdigest()}
        try:
            a,b=locate_unsmoothed_pair(source,result,validation) if args.legacy_unsmoothed else locate_pair(source,result,1 if args.single else 2)
            report=diagnostic_report(source,result,a,b)
            for name,fn in [('full',compare),('upper_fixed_canvas',compare_fixed_canvas)]:
                try:fn(a,b);row[name]='accepted'
                except ValueError as e:row[name]=str(e)
            row.update(max_fixed_length=max(abs(v) for v in report['fixed_canvas_length_change']),max_normalized_length=max(abs(v) for v in report['normalized_length_change']),max_fixed_joint=max(report['fixed_canvas_joint_displacement']),head_ratio_change=report['head_ratio_change'])
            (root/f'case-{index+1}-report.json').write_text(json.dumps(report,indent=2,allow_nan=False))
        except ValueError as e:row['detection_error']=str(e)
        rows.append(row);print(json.dumps(row),flush=True)
        (root/'probe.json').write_text(json.dumps({'production_changed':False,'generation_calls':0,'timestamps_ms':[0,33] if not args.legacy_unsmoothed else None,'tracker_reset_per_pair':True,'legacy_unsmoothed':args.legacy_unsmoothed,'num_poses':1 if args.single or args.legacy_unsmoothed else 2,'tasks_validation':bool(args.legacy_unsmoothed),'rows':rows},indent=2))

if __name__=='__main__':main()
