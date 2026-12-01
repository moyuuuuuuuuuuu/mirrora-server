import unittest
import numpy as np
from body_guard import compare,validate_landmarks,diagnostic_report,BodyGuard,BodyCheckFailure
import io,json
from PIL import Image
from types import SimpleNamespace

class BodyGeometryTest(unittest.TestCase):
    def test_cropped_ankle_is_not_reported_as_generic_detection_failure(self):
        points=[SimpleNamespace(x=.5,y=.5,visibility=1,presence=1)for _ in range(33)]
        points[27].y=1.05;points[27].visibility=.3
        with self.assertRaisesRegex(ValueError,'body_frame_incomplete'):validate_landmarks(points)
        points[27].y=.8
        with self.assertRaisesRegex(ValueError,'body_limbs_occluded'):validate_landmarks(points)
    def setUp(self):
        self.p=np.zeros((33,2),dtype=float)
        for i,xy in {11:(100,100),12:(220,100),13:(90,210),14:(230,210),15:(80,310),16:(240,310),23:(115,300),24:(205,300),25:(110,490),26:(210,490),27:(105,680),28:(215,680)}.items():self.p[i]=xy
        self.p[2]=[145,45];self.p[5]=[175,45]
    def test_head_body_ratio_drift_rejected(self):
        q=self.p.copy();q[2,0]-=3;q[5,0]+=3
        with self.assertRaisesRegex(ValueError,'body_proportions_changed'):compare(self.p,q)
    def test_unchanged_pixels_are_diagnostic_not_a_gate_bypass(self):
        q=self.p.copy();q[26,1]+=50
        image=np.full((750,350,4),255,np.uint8)
        report=diagnostic_report(image,image,self.p,q)
        json.dumps(report,allow_nan=False)
        knee=next(v for v in report['joints'] if v['index']==26)
        self.assertTrue(knee['source_patch_exact'])
        self.assertEqual(knee['displacement_px'],50)
        leg=next(v for v in report['segment_evidence'] if v['joints']==[26,28])
        self.assertTrue(leg['pixels_exact'])
        self.assertTrue(leg['estimator_drift_in_unchanged_segment'])
        self.assertEqual(leg['evidence_class'],'unchanged_pixels')
        changed=image.copy();changed[600,210]=0
        altered=diagnostic_report(image,changed,self.p,q)
        self.assertFalse(next(v for v in altered['segment_evidence'] if v['joints']==[26,28])['pixels_exact'])
        self.assertEqual(next(v for v in altered['segment_evidence'] if v['joints']==[26,28])['evidence_class'],'changed_or_unaligned_pixels_unresolved')
        buf=io.BytesIO();Image.fromarray(image).save(buf,format='PNG')
        guard=BodyGuard.__new__(BodyGuard);poses=iter([self.p,q]);guard.locate=lambda _:next(poses)
        with self.assertRaises(BodyCheckFailure) as caught:guard.check(buf.getvalue(),buf.getvalue())
        self.assertEqual(str(caught.exception),'body_proportions_changed')
        self.assertEqual(caught.exception.report['version'],1)
    def test_different_canvas_never_claims_pixel_identity(self):
        a=np.zeros((750,350,4),np.uint8);b=np.zeros((750,351,4),np.uint8)
        report=diagnostic_report(a,b,self.p,self.p)
        self.assertFalse(report['same_canvas'])
        self.assertTrue(all(v['source_patch_exact'] is None for v in report['joints']))
    def test_subtle_hip_narrowing_rejected(self):
        q=self.p.copy();q[23,0]+=5;q[24,0]-=5
        with self.assertRaisesRegex(ValueError,'body_proportions_changed'):compare(self.p,q)
    def test_translation_and_uniform_scale_allowed(self):
        compare(self.p,self.p*1.3+40)
    def test_leg_stretch_rejected(self):
        q=self.p.copy();q[[27,28],1]+=100
        with self.assertRaisesRegex(ValueError,'body_proportions_changed'):compare(self.p,q)
    def test_hip_width_change_rejected(self):
        q=self.p.copy();q[23,0]-=35;q[24,0]+=35
        with self.assertRaisesRegex(ValueError,'body_proportions_changed'):compare(self.p,q)
    def test_pose_changes_not_accepted_for_tryon(self):
        q=self.p.copy();v=q[15]-q[13];q[15]=q[13]+np.array([-v[1],v[0]])
        compare(self.p,q,True)
        with self.assertRaisesRegex(ValueError,'body_pose_changed'):compare(self.p,q)
    def test_pose_candidate_must_be_upright(self):
        angle=np.deg2rad(20)
        rotation=np.array([[np.cos(angle),-np.sin(angle)],[np.sin(angle),np.cos(angle)]])
        with self.assertRaisesRegex(ValueError,'body_pose_changed'):compare(self.p,self.p@rotation,True)

if __name__=='__main__':unittest.main()
