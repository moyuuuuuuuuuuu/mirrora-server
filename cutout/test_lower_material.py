import io,unittest
import numpy as np
from PIL import Image
from garment_guard import GarmentGuard,clothing_probability


class LowerMaterialTest(unittest.TestCase):
    def test_lower_reference_uses_lower_class_not_coat_or_whole_person(self):
        logits=np.full((1,4,4,4),-20,np.float32)
        logits[:,0]=0;logits[0,1,:2]=30;logits[0,2,2:]=30
        lower=clothing_probability(logits,(4,4),lower=True)
        self.assertTrue(np.all(lower[:2]<.001));self.assertTrue(np.all(lower[2:]>.999))
        with self.assertRaisesRegex(ValueError,'garment_region_not_clear'):
            clothing_probability(logits,(4,4),full=True,lower=True)

    def test_material_is_visible_fabric_cropped_away_from_head_without_warping_pixels(self):
        source=np.zeros((200,100,4),np.uint8);source[5:40,30:70]=[190,80,70,255]
        source[50:100,20:80]=[240,230,210,255];source[100:195,25:75]=[180,160,130,255]
        mask=np.zeros((200,100),np.uint8);mask[100:195,25:75]=255
        guard=GarmentGuard.__new__(GarmentGuard);guard._mask=lambda rgba,full,lower:mask.copy()
        buf=io.BytesIO();Image.fromarray(source).save(buf,format='PNG')
        output=np.array(Image.open(io.BytesIO(guard.lower_material(buf.getvalue()))))
        self.assertEqual(output.shape,(119,74,4))
        visible=output[output[:,:,3]>0]
        np.testing.assert_array_equal(visible,np.tile([180,160,130,255],(len(visible),1)))
        self.assertFalse(np.any(output[:12,:,3]));self.assertFalse(np.any(output[:,:12,3]))
        guard._mask=lambda *args:np.zeros_like(mask)
        with self.assertRaisesRegex(ValueError,'garment_region_not_clear'):guard.lower_material(buf.getvalue())

    def test_styling_plate_keeps_exact_canvas_and_visible_pants_position_without_head_or_upper(self):
        source=np.full((200,100,4),[200,90,80,255],np.uint8)
        source[105:190,25:75]=[180,160,130,255]
        mask=np.zeros((200,100),np.uint8);mask[105:190,25:75]=255
        guard=GarmentGuard.__new__(GarmentGuard);guard._mask=lambda *args:mask.copy()
        buf=io.BytesIO();Image.fromarray(source).save(buf,format='PNG')
        plate=np.array(Image.open(io.BytesIO(guard.lower_material(buf.getvalue(),preserve_canvas=True))))
        self.assertEqual(plate.shape,source.shape)
        np.testing.assert_array_equal(plate[105:190,25:75],source[105:190,25:75])
        self.assertFalse(np.any(plate[:105]));self.assertFalse(np.any(plate[190:]))
        self.assertFalse(np.any(plate[:,:25]));self.assertFalse(np.any(plate[:,75:]))


if __name__=='__main__':unittest.main()
