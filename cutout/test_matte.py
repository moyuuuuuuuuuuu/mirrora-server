import unittest,io,json
import numpy as np
from PIL import Image
from matte import person_mask,clean_matte,guided_edges,estimate_background_hint,background_hint,png_options,BACKGROUND_HINT

class MatteTest(unittest.TestCase):
    def test_only_uniform_opaque_border_supplies_background_evidence(self):
        image=Image.new('RGBA',(100,100),(237,233,222,255))
        hint=estimate_background_hint(image)
        self.assertEqual(hint,{'rgb':[237.,233.,222.],'tolerance':4})
        data=io.BytesIO();image.save(data,format='PNG',**png_options(hint))
        self.assertEqual(background_hint(data.getvalue()),hint)
        self.assertIsNone(estimate_background_hint(Image.new('RGBA',(100,100),(0,0,0,0))))
        noise=np.random.default_rng(7).integers(0,255,(100,100,3),dtype=np.uint8)
        self.assertIsNone(estimate_background_hint(Image.fromarray(noise)))
    def test_furniture_and_detached_islands_removed(self):
        human=np.zeros((100,100),np.uint8);human[15:95,35:65]=255;human[20:23,15:18]=220
        detail=np.zeros_like(human);detail[:,0:30]=160;detail[15:95,35:65]=255;detail[20:23,15:18]=255
        mask=person_mask(human,detail)
        self.assertEqual(int(mask[21,16]),0)
        self.assertEqual(int(mask[60,20]),0)
        self.assertEqual(int(mask[60,50]),255)
    def test_transparent_rgb_cleared_and_core_unchanged(self):
        rgba=np.full((100,100,4),90,np.uint8);rgba[:,:,3]=0;rgba[20:90,35:65,3]=255;rgba[2:5,2:5,3]=200
        result=np.array(clean_matte(Image.fromarray(rgba),rgba[:,:,3]))
        np.testing.assert_array_equal(result[40,50],rgba[40,50])
        self.assertEqual(int(result[3,3,3]),0)
        self.assertTrue(np.all(result[result[:,:,3]==0,:3]==0))
    def test_guidance_preserves_known_background(self):
        mask=np.zeros((100,100),np.uint8);mask[:,50:]=255
        rgb=np.zeros((100,100,3),np.uint8);rgb[:,50:]=190
        out=guided_edges(mask,Image.fromarray(rgb))
        self.assertTrue(np.all(out[:,:50]==0));self.assertGreater(int(out[50,80]),250)

if __name__=='__main__':unittest.main()
