import io,unittest
from unittest.mock import patch
import numpy as np
from PIL import Image
from garment_guard import GarmentGuard,cover_forearm_edges,recover_visible_underlayer,clothing_probability
from face_guard import decode

def png(a):
    out=io.BytesIO();Image.fromarray(a).save(out,format='PNG');return out.getvalue()

class GarmentProtectionTest(unittest.TestCase):
    def setUp(self):
        # These fixtures isolate region composition with explicit known masks;
        # color-guided matting is exercised separately with actual RGB edges.
        stub=patch.object(GarmentGuard,'refine_result',side_effect=lambda result,cloth,reference,hint,editable_cloth=None:(result,cloth))
        stub.start();self.addCleanup(stub.stop)
    def test_explicit_underlayer_restores_only_known_exposed_trousers(self):
        result=np.full((400,240,4),255,np.uint8);result[:,:,:3]=80
        plate=result.copy();plate[:,:,:3]=[30,60,90]
        old=np.zeros((400,240),np.uint8);old[200:300,60:180]=255
        new=old.copy();new[260:300]=0
        plate_cloth=np.zeros_like(old);plate_cloth[:230]=255
        pose=np.zeros((33,2));pose[11]=[70,50];pose[12]=[170,50];pose[23]=[80,250];pose[24]=[160,250]
        plate[280,120,3]=0
        output,restored=recover_visible_underlayer(result,plate,old,new,plate_cloth,pose)
        self.assertTrue(np.array_equal(output[275,120],plate[275,120]))
        self.assertFalse(restored[220,120]);self.assertFalse(restored[250,120]);self.assertFalse(restored[280,120])
        self.assertTrue(np.array_equal(output[320:],result[320:]))
        self.assertTrue(np.array_equal(output[:100],result[:100]))

    def test_full_clothing_includes_trousers_and_dress_classes(self):
        logits=np.full((1,4,2,3),-10.,np.float32)
        logits[0,1,0,0]=10;logits[0,2,0,1]=10;logits[0,3,0,2]=10;logits[0,0,1,:]=10
        full=clothing_probability(logits,(3,2),True)
        upper=clothing_probability(logits,(3,2),False)
        self.assertTrue(np.all(full[0]>.999));self.assertTrue(np.all(full[1]<.001))
        self.assertTrue(upper[0,0]>.999);self.assertTrue(np.all(upper[0,1:]<.001))

    def test_full_scope_preserves_parent_nonclothing_without_warping(self):
        parent=np.full((200,120,4),255,np.uint8);parent[:,:,:3]=[90,60,40]
        base=parent.copy();base[:,:,:3]=[30,50,80]
        result=parent.copy();result[:,:,:3]=np.random.default_rng(11).integers(0,256,(200,120,3),dtype=np.uint8)
        old=np.zeros((200,120),np.uint8);old[45:180,30:90]=255
        new=old.copy();new[100:175,25:95]=255
        guard=GarmentGuard.__new__(GarmentGuard)
        masks=iter([old,new]);guard.mask_full=lambda _:next(masks)
        class NoGeneratedPose:
            def locate(self,_):raise AssertionError('full clothes may not warp to detector coordinates')
        guard.body_guard=NoGeneratedPose()
        out=decode(guard.protect_full(png(parent),png(result),png(base)))
        self.assertTrue(np.array_equal(out[:35],parent[:35])) # parent hair/head
        self.assertTrue(np.array_equal(out[:,0:15],parent[:,0:15])) # exposed hands
        self.assertTrue(np.array_equal(out[190:],parent[190:])) # shoes
        self.assertTrue(np.array_equal(out[60:160,40:80],result[60:160,40:80]))

    def test_full_scope_rejects_changed_canvas(self):
        guard=GarmentGuard.__new__(GarmentGuard)
        base=png(np.zeros((10,10,4),np.uint8));other=png(np.zeros((11,10,4),np.uint8))
        with self.assertRaisesRegex(ValueError,'edit_region_canvas_mismatch'):guard.protect_full(base,base,other)
    def test_previous_styling_never_becomes_body_reference(self):
        base=np.full((160,100,4),255,np.uint8)
        previous=base.copy();previous[:,:,:3]=[100,80,60]
        generated=base.copy();generated[:,:,:3]=[20,50,90]
        mask=np.zeros((160,100),np.uint8);mask[35:100,30:70]=255
        points=np.zeros((33,2));points[11]=[30,40];points[12]=[70,40]
        points[23]=[35,100];points[24]=[65,100]
        expected=png(base)
        class OriginalOnly:
            def locate(self,data):
                if data!=expected:raise AssertionError('generated parent used as anatomy')
                return points
        guard=GarmentGuard.__new__(GarmentGuard);guard.body_guard=OriginalOnly()
        guard.mask=lambda _:mask.copy()
        out=decode(guard.protect(png(previous),png(generated),expected))
        self.assertTrue(np.array_equal(out[:20],previous[:20]))
        self.assertTrue(np.array_equal(out[120:],previous[120:]))
        self.assertTrue(np.array_equal(out[50:90,40:60],generated[50:90,40:60]))

    def sleeve_fixture(self):
        source=np.zeros((400,240,4),np.uint8);source[145:330,20:70]=[180,130,100,255]
        result=np.zeros_like(source);result[145:301,23:68]=[40,70,120,255]
        cloth=result[:,:,3].copy();original=np.zeros_like(cloth)
        pose=np.zeros((33,2));pose[11]=[80,50];pose[12]=[160,50]
        pose[23]=[90,250];pose[24]=[150,250];pose[13]=[45,150];pose[15]=[45,300]
        return source,result,cloth,original,pose

    def test_small_sleeve_gap_covered_without_moving_person_or_hand(self):
        source,result,cloth,original,pose=self.sleeve_fixture();before=source.copy()
        out,mask=cover_forearm_edges(source,result,cloth,original,pose)
        self.assertTrue(np.array_equal(source,before))
        self.assertTrue(np.array_equal(out[220,20:70],np.tile([40,70,120,255],(50,1))))
        self.assertTrue(np.all(mask[220,20:70]==255))
        self.assertTrue(np.array_equal(out[300:],result[300:]))

    def test_large_gap_and_short_sleeve_are_not_invented(self):
        source,result,cloth,original,pose=self.sleeve_fixture()
        shifted=np.roll(result,25,axis=1);shiftmask=shifted[:,:,3].copy()
        out,mask=cover_forearm_edges(source,shifted,shiftmask,original,pose)
        self.assertTrue(np.array_equal(out,shifted))
        short=result.copy();short[180:]=0
        out,mask=cover_forearm_edges(source,short,short[:,:,3],original,pose)
        self.assertTrue(np.array_equal(out[180:],short[180:]))

    def test_single_scanline_exposure_does_not_make_an_isolated_fabric_spike(self):
        source,result,cloth,original,pose=self.sleeve_fixture()
        source[220,19:20]=[180,130,100,255]
        out,mask=cover_forearm_edges(source,result,cloth,original,pose)
        left=[np.flatnonzero(mask[y]>127)[0] for y in range(216,225)]
        self.assertLessEqual(max(abs(np.diff(left))),1)
        self.assertTrue(np.array_equal(out[300:],result[300:]))
        self.assertTrue(np.array_equal(source[220,19:20],np.tile([180,130,100,255],(1,1))))

    def test_upper_arm_sliver_is_covered_without_an_elbow_seam(self):
        source,result,cloth,original,pose=self.sleeve_fixture()
        source[60:330,20:70]=[180,130,100,255]
        result[60:301,23:68]=[40,70,120,255];cloth=result[:,:,3].copy()
        pose[11]=[45,50];pose[13]=[45,150];pose[15]=[45,300]
        out,mask=cover_forearm_edges(source,result,cloth,original,pose)
        for y in [120,149,150,151,220]:
            self.assertTrue(np.array_equal(out[y,20:70],np.tile([40,70,120,255],(50,1))),y)
        self.assertTrue(np.array_equal(out[300:],result[300:]))

    def test_sleeve_extension_does_not_stretch_transparent_skin_colored_fringe(self):
        source,result,cloth,original,pose=self.sleeve_fixture()
        result[145:301,23:25]=[180,130,100,64]
        result[145:301,66:68]=[180,130,100,64]
        out,_=cover_forearm_edges(source,result,cloth,original,pose)
        self.assertTrue(np.array_equal(out[220,20:70],np.tile([40,70,120,255],(50,1))))

    def test_semantic_collar_not_cut_at_shoulder_height(self):
        source=np.full((160,100,4),255,np.uint8);result=source.copy();result[:,:,:3]=[20,50,90]
        mask=np.zeros((160,100),np.uint8);mask[20:100,30:70]=255
        points=np.zeros((33,2));points[11]=[30,50];points[12]=[70,50]
        points[23]=[35,100];points[24]=[65,100]
        guard=GarmentGuard.__new__(GarmentGuard);guard.mask=lambda _:mask.copy()
        class Base:
            def locate(self,_):return points
        guard.body_guard=Base()
        actual=decode(guard.protect(png(source),png(result)))
        self.assertTrue(np.array_equal(actual[26,50],result[26,50]))
        self.assertTrue(np.array_equal(actual[:15],source[:15]))

    def test_regular_hem_is_not_sliced_at_previous_hip_limit(self):
        source=np.full((400,240,4),255,np.uint8);result=source.copy();result[:,:,:3]=[30,50,90]
        mask=np.zeros((400,240),np.uint8);mask[50:300,60:180]=255
        points=np.zeros((33,2));points[11]=[70,50];points[12]=[170,50]
        points[23]=[80,250];points[24]=[160,250]
        guard=GarmentGuard.__new__(GarmentGuard);guard.mask=lambda _:mask.copy()
        class Base:
            def locate(self,_):return points
        guard.body_guard=Base()
        out=decode(guard.protect(png(source),png(result)))
        self.assertTrue(np.array_equal(out[295,120],result[295,120]))
        self.assertTrue(np.array_equal(out[310:],source[310:]))
        mask[300:340,60:180]=255
        with self.assertRaisesRegex(ValueError,'garment_region_not_clear'):guard.protect(png(source),png(result))

    def test_fabric_is_not_resampled_and_wrists_are_not_cut_out(self):
        source=np.full((160,100,4),255,np.uint8)
        result=source.copy()
        result[:,:,:3]=np.random.default_rng(7).integers(0,256,(160,100,3),dtype=np.uint8)
        mask=np.zeros((160,100),np.uint8);mask[35:100,10:90]=255
        points=np.zeros((33,2));points[11]=[30,40];points[12]=[70,40]
        points[23]=[35,100];points[24]=[65,100]
        points[15]=[15,90];points[16]=[85,90]
        class FixedBase:
            def locate(self,data):
                # Result-dependent landmark displacement must not warp fabric.
                if data!=png(source):raise AssertionError('result pose requested')
                return points
        guard=GarmentGuard.__new__(GarmentGuard)
        guard.body_guard=FixedBase();guard.mask=lambda _:mask.copy()
        out=decode(guard.protect(png(source),png(result)))
        self.assertTrue(np.array_equal(out[40:96,14:86],result[40:96,14:86]))
        self.assertTrue(np.array_equal(out[120:],source[120:]))
        self.assertTrue(np.array_equal(out[:20],source[:20]))

    def test_unedited_pixels_exact_and_old_silhouette_removed(self):
        source=np.full((100,80,4),255,np.uint8);source[:,:,:3]=[25,90,150]
        result=np.zeros_like(source);result[30:60,20:60]=[200,40,50,255]
        source_mask=np.zeros((100,80),np.uint8);source_mask[20:70,15:65]=255
        target_mask=np.zeros_like(source_mask);target_mask[30:60,20:60]=255
        guard=GarmentGuard.__new__(GarmentGuard);masks=iter([source_mask,target_mask]);guard.mask=lambda _:next(masks)
        out=decode(guard.protect(png(source),png(result)))
        # Protected head, hands and lower-body test areas leave a margin around
        # the old garment's antialiased edge.
        outside=np.ones((100,80),bool);outside[15:75,10:70]=False
        self.assertTrue(np.array_equal(out[outside],source[outside]))
        self.assertTrue(np.array_equal(out[45,40],result[45,40]))
        self.assertEqual(out[25,40,3],0)
    def test_different_canvas_rejected(self):
        guard=GarmentGuard.__new__(GarmentGuard)
        with self.assertRaisesRegex(ValueError,'edit_region_canvas_mismatch'):
            guard.protect(png(np.zeros((10,10,4),np.uint8)),png(np.zeros((11,10,4),np.uint8)))
