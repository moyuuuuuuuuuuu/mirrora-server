import unittest
import numpy as np
from garment_guard import upper_probability,refine_cloth_probability

class ClothProbabilityTest(unittest.TestCase):
    def test_adjacent_background_and_lower_clothing_cannot_invent_an_upper_class(self):
        # Interpolating integer labels 0 and 2 can invent label 1. Neither input
        # cell predicts upper clothing, so its probability must stay near zero.
        scores=np.full((1,4,2,2),-20,np.float32)
        scores[:,0,:,0]=20;scores[:,2,:,1]=20
        mask=upper_probability(scores,(50,50))
        self.assertLess(float(mask.max()),.00001)
    def test_upper_probability_retains_soft_subpixel_transition(self):
        scores=np.full((1,4,2,2),-20,np.float32)
        scores[:,0,:,0]=20;scores[:,1,:,1]=20
        probability=upper_probability(scores,(50,50))
        self.assertTrue(np.any((probability>.1)&(probability<.9)))
        self.assertGreater(float(probability[:,-1].min()),.99)
    def test_bad_model_output_fails_closed(self):
        for logits in [np.zeros((1,3,2,2)),np.full((1,4,2,2),np.nan)]:
            with self.assertRaisesRegex(ValueError,'garment_region_not_clear'):upper_probability(logits,(10,10))
    def test_refinement_drops_distant_components_and_transparent_pixels(self):
        p=np.zeros((80,80),np.float32);p[10:60,20:60]=1;p[70:74,70:74]=1
        rgb=np.full((80,80,3),100,np.uint8);alpha=np.full((80,80),255,np.uint8);alpha[30:40,30:40]=0
        mask=refine_cloth_probability(p,rgb,alpha)
        self.assertEqual(int(mask[71,71]),0)
        self.assertEqual(int(mask[35,35]),0)
        self.assertGreater(int(mask[20,40]),200)

if __name__=='__main__':unittest.main()
