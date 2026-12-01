import unittest
import numpy as np
from body_guard import compare,compare_fixed_canvas,validate_landmarks,diagnostic_report,BodyGuard,BodyCheckFailure,fixed_pose_image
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
    def test_fixed_guide_does_not_recenter_scale_or_repose_source(self):
        before=self.p.copy()
        data=fixed_pose_image(self.p,(495,1484));im=Image.open(io.BytesIO(data))
        self.assertEqual(im.size,(495,1484));rgb=np.array(im)
        for i in (11,12,15,16,23,24,27,28):
            x,y=self.p[i].astype(int)
            np.testing.assert_array_equal(rgb[y,x],[45,105,130])
        np.testing.assert_array_equal(self.p,before)
    def test_fixed_guide_visible_outline_stays_at_original_pixels(self):
        alpha=np.zeros((1484,495),np.uint8);alpha[20:720,60:260]=255
        before=alpha.copy();points=self.p.copy()
        rgb=np.array(Image.open(io.BytesIO(fixed_pose_image(self.p,(495,1484),alpha))))
        np.testing.assert_array_equal(rgb[400,150],[170,176,180])
        np.testing.assert_array_equal(rgb[400,300],[238,235,229])
        for i in (11,12,15,16,23,24,27,28):
            x,y=self.p[i].astype(int);np.testing.assert_array_equal(rgb[y,x],[45,105,130])
        np.testing.assert_array_equal(alpha,before);np.testing.assert_array_equal(self.p,points)
        for invalid in [np.full_like(alpha,255),np.zeros_like(alpha),alpha[:100]]:
            with self.assertRaisesRegex(ValueError,'body_not_clear'):fixed_pose_image(self.p,(495,1484),invalid)
    def test_fixed_canvas_rejects_uniform_scaling_that_generic_pose_normalizes_away(self):
        q=self.p*1.081
        compare(self.p,q)
        with self.assertRaisesRegex(ValueError,'body_proportions_changed'):compare_fixed_canvas(self.p,q)
    def test_photo_guide_keeps_face_and_photographic_detail_without_resampling(self):
        rgba=np.zeros((750,350,4),np.uint8)
        rgba[20:710,60:260]=[101,131,171,255]
        rgba[400:410,150:160]=[43,74,115,255]
        original=rgba.copy();points=self.p.copy()
        rgb=np.array(Image.open(io.BytesIO(fixed_pose_image(self.p,(350,750),rgba[:,:,3],rgba))))
        np.testing.assert_array_equal(rgb[400:410,150:160],rgba[400:410,150:160,:3])
        # No synthetic head marker or line may overwrite the face reference.
        np.testing.assert_array_equal(rgb[20:85,130:190],rgba[20:85,130:190,:3])
        for i in (11,12,15,16,23,24,27,28):
            x,y=self.p[i].astype(int);np.testing.assert_array_equal(rgb[y,x],[45,105,130])
        np.testing.assert_array_equal(rgba,original);np.testing.assert_array_equal(self.p,points)
    def test_fixed_canvas_rejects_translation_instead_of_recentering_it_away(self):
        q=self.p+[21,0]
        compare(self.p,q)
        with self.assertRaisesRegex(ValueError,'body_pose_changed'):compare_fixed_canvas(self.p,q)
    def test_fixed_canvas_checks_hip_and_shoulder_width_at_original_eight_percent_limit(self):
        for pair in [(11,12),(23,24)]:
            q=self.p.copy();mid=(q[pair[0]]+q[pair[1]])/2
            q[list(pair)]=mid+(q[list(pair)]-mid)*1.081
            with self.assertRaisesRegex(ValueError,'body_proportions_changed'):compare_fixed_canvas(self.p,q)
    def test_fixed_canvas_checks_head_and_torso_separately(self):
        q=self.p.copy();q[2,0]-=1.3;q[5,0]+=1.3
        with self.assertRaisesRegex(ValueError,'body_proportions_changed'):compare_fixed_canvas(self.p,q)
        q=self.p.copy();q[[23,24,25,26,27,28],1]+=17
        with self.assertRaisesRegex(ValueError,'body_proportions_changed'):compare_fixed_canvas(self.p,q)
    def test_fixed_canvas_does_not_multiply_torso_estimation_drift_into_unchanged_limbs(self):
        # Translate the lower skeleton by 12px: torso +6%, individual projected
        # lengths remain within the same 8% bound and displacement within .10.
        q=self.p.copy();q[[23,24,25,26,27,28],1]+=12
        compare_fixed_canvas(self.p,q)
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
    def test_upper_only_rejects_changed_lower_pixels_even_when_detector_misses_them(self):
        source=np.zeros((750,350,4),np.uint8);source[100:700,100:220]=255
        result=source.copy();result[650:700]=0
        def png(a):
            buf=io.BytesIO();Image.fromarray(a).save(buf,format='PNG');return buf.getvalue()
        guard=BodyGuard.__new__(BodyGuard);guard.locate=lambda _:self.p.copy()
        # Fixed landmarks simulate the demonstrated detector false negative.
        guard.check(png(source),png(result))
        with self.assertRaises(BodyCheckFailure) as caught:
            guard.check(png(source),png(result),upper=True)
        self.assertEqual(str(caught.exception),'body_pose_changed')
        self.assertGreater(caught.exception.report['visible_geometry']['regions'][1]['rgba_changed_pixels'],0)
        guard.check(png(source),png(source),upper=True)
    def test_subtle_hip_narrowing_rejected(self):
        q=self.p.copy();q[23,0]+=5;q[24,0]-=5
        with self.assertRaisesRegex(ValueError,'body_proportions_changed'):compare(self.p,q)
    def test_previous_trousers_are_preserved_but_never_used_as_anatomy(self):
        source=np.full((750,350,4),255,np.uint8)
        previous=source.copy();previous[400:700,:,:3]=[30,60,90]
        result=previous.copy();result[110:280,110:210,:3]=[180,120,80]
        def png(image):
            buf=io.BytesIO();Image.fromarray(image).save(buf,format='PNG');return buf.getvalue()
        base,old,new=map(png,[source,previous,result])
        guard=BodyGuard.__new__(BodyGuard)
        def locate(data):
            if data==old:raise AssertionError('previous look used as anatomy')
            return self.p.copy()
        guard.locate=locate
        guard.check(base,new,upper=True,preserved=old)
        with self.assertRaises(BodyCheckFailure):guard.check(base,new,upper=True)
        drift=result.copy();drift[650]=0
        with self.assertRaises(BodyCheckFailure):guard.check(base,png(drift),upper=True,preserved=old)
        distorted=self.p.copy();distorted[11,0]-=20
        guard.locate=lambda data:self.p.copy() if data==base else distorted
        with self.assertRaisesRegex(BodyCheckFailure,'body_proportions_changed'):
            guard.check(base,new,upper=True,preserved=old)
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
