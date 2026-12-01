import unittest
import numpy as np
from garment_guard import harmonize_exposed_lower,composite_clothing,recover_visible_underlayer
from face_guard import decode


class LowerHarmonizationTest(unittest.TestCase):
    def fixture(self):
        pose=np.zeros((33,2));pose[11]=[50,20];pose[12]=[150,20];pose[23]=[60,100];pose[24]=[140,100]
        result=np.full((180,200,4),[180,160,130,255],np.uint8)
        plate=result.copy();plate[:,:,:3]=[190,175,150]
        old=np.zeros((180,200),np.uint8);old[90:120,45:80]=255
        upper=np.zeros_like(old);known=np.zeros_like(old);known[80:123,80:130]=255
        lower=np.zeros_like(old);lower[80:123,40:160]=255
        return result,plate,old,upper,known,lower,pose

    def test_only_exposed_fabric_and_bounded_shadow_band_blend_without_geometry_change(self):
        args=self.fixture();source=args[0].copy();plate=args[1].copy()
        output,exposed=harmonize_exposed_lower(*args)
        self.assertTrue(exposed[100,60]);self.assertFalse(exposed[100,100])
        np.testing.assert_array_equal(output[100,60],[190,175,150,255])
        np.testing.assert_array_equal(output[~exposed],source[~exposed])
        np.testing.assert_array_equal(output[:,:,3],source[:,:,3]);np.testing.assert_array_equal(args[1],plate)
        # Interior texture gradients remain; no stretched parent trouser patch.
        args[0][100,60,:3]-=5
        shaded,_=harmonize_exposed_lower(*args)
        np.testing.assert_array_equal(shaded[100,60,:3].astype(int)-output[100,60,:3],[-5,-5,-5])
        self.assertFalse(np.any(exposed[124:])) # unchanged original upper bound
        self.assertFalse(np.any(exposed[:80]))

    def test_old_pale_coat_cannot_supply_a_white_edge_or_texture(self):
        args=self.fixture();args[1][:,:,:3]=args[0][:,:,:3]
        args[1][args[2]>127,:3]=255
        out,mask=harmonize_exposed_lower(*args)
        self.assertTrue(np.any(mask));np.testing.assert_array_equal(out,args[0])

    def test_seam_band_preserves_current_button_edges_instead_of_shifted_generated_button(self):
        args=self.fixture();args[1][95:105,85:88,:3]=60
        args[0][95:105,89:92,:3]=60
        out,mask=harmonize_exposed_lower(*args)
        # With constant matched illumination, final composition keeps every
        # current button pixel and removes the shifted second generated button.
        # A relightable band need not have an empty internal paint mask.
        plate_upper=np.zeros_like(args[2]);plate_upper[args[2]>127]=255
        out,_=recover_visible_underlayer(out,args[1],args[2],args[3],plate_upper,args[6],exclude=mask)
        final=decode(composite_clothing(args[1],out,args[2],args[3]))
        np.testing.assert_array_equal(final[args[4]>240],args[1][args[4]>240])

    def test_patch_disconnected_from_visible_current_fabric_is_not_assigned_guessed_color(self):
        args=self.fixture();args[4][:]=0;args[4][80:123,110:150]=255
        args[5][:,82:106]=0
        with self.assertRaisesRegex(ValueError,'garment_region_not_clear'):harmonize_exposed_lower(*args)

    def test_single_opaque_fringe_pixel_uses_same_garment_support_without_painting_matte_gap(self):
        args=self.fixture();args[2][:]=0;args[2][100,60]=255
        for y,x in [(99,60),(101,60),(100,59),(100,61)]:args[0][y,x]=0
        out,paint=harmonize_exposed_lower(*args)
        self.assertTrue(paint[100,60]);np.testing.assert_array_equal(out[100,60],[190,175,150,255])
        np.testing.assert_array_equal(out[~paint],args[0][~paint])

    def test_old_cast_shadow_is_removed_without_using_it_as_color_donor(self):
        args=self.fixture();args[1][90:120,80:82,:3]=70
        out,paint=harmonize_exposed_lower(*args)
        self.assertTrue(paint[100,80]);self.assertGreater(out[100,80,0],160)
        np.testing.assert_array_equal(out[:,:,3],args[0][:,:,3])

    def test_long_cast_shadow_fragment_is_not_preserved_as_a_compact_trouser_button(self):
        args=self.fixture();args[1][84:123,84:86,:3]=70
        out,paint=harmonize_exposed_lower(*args)
        self.assertTrue(paint[100,84]);self.assertGreater(out[100,84,0],100)

    def test_old_upper_mixed_rim_is_not_preserved_as_a_trouser_detail(self):
        args=self.fixture();plate_upper=args[2].copy()
        # The composite includes the old upper fringe, but the semantic lower
        # class falsely labels that white mixed rim as visible trouser fabric.
        args[2][90:120,80:83]=255;args[1][94:106,80:83,:3]=250
        out,paint=harmonize_exposed_lower(*args,plate_upper=plate_upper)
        self.assertTrue(paint[100,82]);self.assertLess(out[100,82,0],220)
        np.testing.assert_array_equal(out[:,:,3],args[0][:,:,3])

    def test_new_upper_shadow_relights_known_trousers_without_copying_old_lighting(self):
        args=self.fixture();args[3][90,100]=255;args[5][90,100]=0
        args[0][95,100,:3]-=20
        out,paint=harmonize_exposed_lower(*args)
        self.assertEqual(args[2][95,100],0);self.assertTrue(paint[95,100])
        self.assertLess(out[95,100,0],args[1][95,100,0])
        np.testing.assert_array_equal(out[:,:,3],args[0][:,:,3])

    def test_unsupported_old_compact_shadow_cannot_be_frozen_as_a_button(self):
        args=self.fixture();args[1][95:105,84:86,:3]=70
        out,paint=harmonize_exposed_lower(*args)
        self.assertTrue(paint[100,84]);self.assertGreater(out[100,84,0],150)

    def test_uncertain_upper_lower_split_uses_generated_seam_rgb_without_recoloring_it(self):
        args=self.fixture();args[3][100,60]=150;args[5][100,60]=80
        out,paint=harmonize_exposed_lower(*args)
        self.assertTrue(paint[100,60])
        np.testing.assert_array_equal(out[100,60],args[0][100,60])

    def test_missing_current_material_is_not_replaced_with_original_trousers(self):
        args=self.fixture();args[4][:]=0
        with self.assertRaisesRegex(ValueError,'garment_region_not_clear'):harmonize_exposed_lower(*args)
        args[2][:]=0
        out,mask=harmonize_exposed_lower(*args);np.testing.assert_array_equal(out,args[0]);self.assertFalse(np.any(mask))

    def test_skin_and_target_upper_are_never_recolored(self):
        args=self.fixture();args[3][100,60]=255;args[5][100,61]=0
        out,mask=harmonize_exposed_lower(*args)
        self.assertFalse(mask[100,60]);self.assertFalse(mask[100,61])
        np.testing.assert_array_equal(out[100,60:62],args[0][100,60:62])


if __name__=='__main__':unittest.main()
