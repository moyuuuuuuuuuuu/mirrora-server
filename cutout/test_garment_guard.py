import io,unittest
import numpy as np
from PIL import Image
from garment_guard import GarmentGuard
from face_guard import decode

def png(a):
    out=io.BytesIO();Image.fromarray(a).save(out,format='PNG');return out.getvalue()

class GarmentProtectionTest(unittest.TestCase):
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
