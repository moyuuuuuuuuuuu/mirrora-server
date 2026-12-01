import unittest
import numpy as np
from garment_guard import refine_generated_cloth,inner_background_seeds

class GeneratedClothMatteTest(unittest.TestCase):
    def test_only_original_air_gaps_between_contrasting_cloth_supply_seeds(self):
        image=np.zeros((45,60,4),np.uint8);image[5:40,5:55]=[25,35,60,255]
        cloth=np.zeros((45,60),np.uint8);cloth[5:40,5:55]=255
        # Shadowed background strip exits into known transparent background.
        image[5:40,29:31]=[226,222,221,255];cloth[5:40,29:31]=205
        reference=np.zeros_like(image)
        reference[5:40,5:29]=[25,35,60,255];reference[5:40,31:55]=[25,35,60,255]
        hint={'rgb':[237,231,222],'tolerance':7}
        seeds=inner_background_seeds(image,cloth,reference,hint)
        self.assertTrue(seeds[20,30]);self.assertFalse(seeds[20,20])
        opaque=image.copy();opaque[:,:,3]=255
        self.assertTrue(inner_background_seeds(opaque,cloth,reference,hint)[20,30])
        # A hem may close the real background gap; original fabric decoration
        # must still be preserved instead of becoming a hole.
        closed=cloth.copy();closed[5:10,29:31]=255;closed[35:40,29:31]=255
        self.assertTrue(inner_background_seeds(image,closed,reference,hint)[20,30])
        decorated=reference.copy();decorated[10:35,29:31]=255
        self.assertFalse(inner_background_seeds(image,closed,decorated,hint).any())
        # Original person pixels and low-contrast pale fabric are vetoes.
        reference[20,30]=255
        self.assertFalse(inner_background_seeds(image,cloth,reference,hint)[20,30])
        pale=image.copy();pale[5:40,5:29,:3]=[216,208,192];pale[5:40,31:55,:3]=[216,208,192]
        self.assertFalse(inner_background_seeds(pale,cloth,reference,hint).any())
        self.assertFalse(inner_background_seeds(image,cloth,np.zeros_like(image),hint).any())
    def test_dark_fold_is_not_erased_as_background(self):
        image=np.full((80,80,4),255,np.uint8);image[:,:,:3]=[238,234,226]
        image[10:70,15:65,:3]=[170,145,100]
        image[30:60,30:36,:3]=[145,120,80]
        mask=np.zeros((80,80),np.uint8);mask[10:70,15:65]=255
        mask[29:61,29:37]=160;mask[32:58,31:35]=80
        # Original person is narrower; this actual garment extends beyond it.
        reference=np.zeros_like(image)
        out,alpha=refine_generated_cloth(image,mask,reference,{'rgb':[238,234,226],'tolerance':4})
        np.testing.assert_array_equal(out,image)
        np.testing.assert_array_equal(alpha,mask)
        legacy,_=refine_generated_cloth(image,mask,reference)
        np.testing.assert_array_equal(legacy,image)

    def test_removing_wider_old_sleeve_can_expose_air_but_not_skin(self):
        image=np.zeros((45,60,4),np.uint8);image[5:40,5:55]=[25,35,60,255]
        cloth=np.zeros((45,60),np.uint8);cloth[5:40,5:55]=255
        image[5:40,29:31]=[236,229,221,255];cloth[5:40,29:31]=205
        reference=image.copy();reference[5:40,29:31]=[180,180,180,255]
        editable=np.zeros_like(cloth);editable[5:30,29:31]=255
        hint={'rgb':[236,229,221],'tolerance':7}
        seeds=inner_background_seeds(image,cloth,reference,hint,editable)
        self.assertTrue(seeds[20,30]);self.assertFalse(seeds[35,30])
        result,_=refine_generated_cloth(image,cloth,reference,hint,editable)
        self.assertEqual(result[20,30,3],0)
        np.testing.assert_array_equal(result[35,30],image[35,30])
        pale=image.copy();pale[5:40,5:29,:3]=[216,208,192];pale[5:40,31:55,:3]=[216,208,192]
        self.assertFalse(inner_background_seeds(pale,cloth,reference,hint,editable).any())
    def test_enclosed_background_hole_removed_without_touching_original_skin(self):
        image=np.full((80,80,4),255,np.uint8);image[:,:,:3]=[238,234,226]
        image[10:70,15:65,:3]=[20,40,80]
        image[30:60,30:36,:3]=[238,234,226]
        mask=np.zeros((80,80),np.uint8);mask[10:70,15:65]=255
        mask[29:61,29:37]=160;mask[32:58,31:35]=80
        reference=np.zeros_like(image);reference[8:20,5:12]=[160,110,90,255]
        before=image.copy()
        out,alpha=refine_generated_cloth(image,mask,reference,{'rgb':[238,234,226],'tolerance':4})
        self.assertEqual(int(out[45,33,3]),0)
        np.testing.assert_array_equal(alpha,mask)
        np.testing.assert_array_equal(out[20,50],before[20,50])
        np.testing.assert_array_equal(out[8:20,5:12],before[8:20,5:12])
        np.testing.assert_array_equal(image,before)
    def test_missing_foreground_or_background_rejected(self):
        image=np.full((20,20,4),255,np.uint8)
        for value in (0,160,255):
            with self.assertRaisesRegex(ValueError,'garment_region_not_clear'):
                refine_generated_cloth(image,np.full((20,20),value,np.uint8),np.zeros_like(image),{'rgb':[255,255,255],'tolerance':4})

    def test_person_matting_brightened_background_still_removes_gap(self):
        image=np.full((80,80,4),255,np.uint8);image[:,:,:3]=[236,229,219]
        image[10:70,15:65,:3]=[20,40,80];image[30:60,30:36,:3]=[255,255,250]
        mask=np.zeros((80,80),np.uint8);mask[10:70,15:65]=255
        mask[29:61,29:37]=160;mask[32:58,31:35]=80
        out,_=refine_generated_cloth(image,mask,np.zeros_like(image),{'rgb':[236,229,219],'tolerance':10})
        self.assertEqual(int(out[45,33,3]),0)

if __name__=='__main__':unittest.main()
