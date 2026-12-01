import unittest
import numpy as np
from visible_geometry import visible_geometry


class VisibleGeometryTest(unittest.TestCase):
    def setUp(self):
        self.image=np.zeros((300,160,4),np.uint8)
        self.image[20:160,40:120]=[80,90,100,255]
        self.image[160:280,45:70]=[40,50,60,255]
        self.image[160:280,90:115]=[40,50,60,255]
        self.p=np.zeros((33,2))
        self.p[11]=[40,40];self.p[12]=[120,40]
        self.p[23]=[50,140];self.p[24]=[110,140]
        self.p[25]=[60,210];self.p[26]=[100,210]

    def test_color_change_is_not_called_geometry_change(self):
        b=self.image.copy();b[40:140,45:115,:3]=180
        report=visible_geometry(self.image,b,self.p)
        self.assertFalse(report['rgba_exact'])
        upper=report['regions'][0]
        self.assertGreater(upper['rgba_changed_pixels'],0)
        self.assertEqual(upper['silhouette_changed_pixels'],0)
        self.assertEqual(upper['interpretation'],'clothing_outline_not_anatomy')

    def test_shorter_legs_detected_even_if_pose_coordinates_are_identical(self):
        b=self.image.copy();b[255:]=0
        lower=visible_geometry(self.image,b,self.p)['regions'][1]
        self.assertEqual(lower['bottom_delta_px'],-25)
        self.assertGreater(lower['silhouette_changed_pixels'],0)
        self.assertLess(lower['silhouette_iou'],1)

    def test_wider_upper_outline_not_claimed_to_be_wider_anatomy(self):
        b=self.image.copy();b[40:140,30:130]=[80,90,100,255]
        upper=visible_geometry(self.image,b,self.p)['regions'][0]
        self.assertEqual(upper['edge_displacement_max_px'],10)
        self.assertEqual(upper['row_span_change_max'],.25)
        self.assertEqual(upper['interpretation'],'clothing_outline_not_anatomy')

    def test_unaligned_canvas_not_compared_or_resized(self):
        self.assertEqual(visible_geometry(self.image,self.image[:290],self.p)['assessment'],'unaligned_not_measured')

    def test_transparent_rgb_changes_do_not_claim_silhouette_change(self):
        b=self.image.copy();b[0,0,:3]=255
        report=visible_geometry(self.image,b,self.p)
        self.assertFalse(report['rgba_exact'])
        self.assertTrue(all(r['silhouette_changed_pixels']==0 for r in report['regions']))

if __name__=='__main__':unittest.main()
