import unittest
import numpy as np
from PIL import Image
from matte import defringe_uniform_background


class DefringeTest(unittest.TestCase):
    def fixture(self,foreground=30):
        raw=np.full((24,24,3),238,np.uint8);raw[:,6:]=foreground
        raw[:,5]=round((238+foreground)/2)
        result=np.zeros((24,24,4),np.uint8);result[:,5:]=[foreground]*3+[255]
        result[:,5,:3]=255
        mask=np.zeros((24,24),np.uint8);mask[:,6:]=255;mask[:,5]=160
        return Image.fromarray(raw),Image.fromarray(result),mask,{'rgb':[238,238,238],'tolerance':4}

    def test_raw_observed_edge_recovers_coverage_and_fabric_color_without_resampling(self):
        args=self.fixture();before=np.array(args[1]);out=np.array(defringe_uniform_background(*args))
        np.testing.assert_allclose(out[:,5,3],128,atol=1)
        np.testing.assert_allclose(out[:,5,:3],30,atol=1)
        np.testing.assert_array_equal(out[:,6:],before[:,6:]);np.testing.assert_array_equal(out[:,:5],before[:,:5])

    def test_low_contrast_fabric_and_confident_white_piping_are_not_erased(self):
        args=self.fixture(220);np.testing.assert_array_equal(np.array(defringe_uniform_background(*args)),np.array(args[1]))
        args=self.fixture();args[2][:,5]=255
        np.testing.assert_array_equal(np.array(defringe_uniform_background(*args)),np.array(args[1]))

    def test_no_measured_background_or_incompatible_color_does_not_guess(self):
        args=self.fixture();self.assertIs(defringe_uniform_background(*args[:3],None),args[1])
        raw=np.array(args[0]);raw[:,5]=[240,90,180]
        out=defringe_uniform_background(Image.fromarray(raw),*args[1:])
        np.testing.assert_array_equal(np.array(out),np.array(args[1]))


if __name__=='__main__':unittest.main()
