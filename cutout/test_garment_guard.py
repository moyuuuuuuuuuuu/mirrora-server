import io,unittest
import numpy as np
from PIL import Image
from garment_guard import GarmentGuard,cover_forearm_edges
from face_guard import decode

def png(a):
    out=io.BytesIO();Image.fromarray(a).save(out,format='PNG');return out.getvalue()

class GarmentProtectionTest(unittest.TestCase):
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
