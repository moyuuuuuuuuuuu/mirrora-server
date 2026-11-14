import unittest
import numpy as np
import cv2
import io
from PIL import Image
from face_guard import similarity,composite,FaceGuard


class FaceGuardTest(unittest.TestCase):
    def test_saved_face_pixels_and_canvas_stay_exact_across_rounds(self):
        from face_guard import OVAL,ANCHORS
        rng=np.random.default_rng(7)
        source=rng.integers(30,220,(240,200,4),dtype=np.uint8);source[:,:,3]=255
        generated=np.full((280,240,4),180,np.uint8);generated[:,:,3]=255
        points=np.full((468,2),[100,90],np.float32)
        theta=np.linspace(0,2*np.pi,len(OVAL),endpoint=False)
        points[OVAL]=np.stack([100+60*np.cos(theta),90+70*np.sin(theta)],axis=1)
        points[ANCHORS]=[[70,75],[80,75],[120,75],[130,75],[100,90],[80,115],[120,115]]
        def encode(a):
            b=io.BytesIO();Image.fromarray(a).save(b,format='PNG');return b.getvalue()
        guard=object.__new__(FaceGuard)
        guard.locate=lambda a:(points.copy() if a.shape[0]==240 else points*1.1+[10,8],np.eye(3))
        for _ in range(3):
            out,mask,_=guard.protect(encode(source),encode(generated))
            pixels=np.array(Image.open(io.BytesIO(out)))
            self.assertEqual(pixels.shape,source.shape)
            np.testing.assert_array_equal(pixels[mask==1],source[mask==1])

    def test_comparison_matches_eye_scale_and_canvas_without_mutating_result(self):
        source=np.zeros((160,100,4),np.uint8)
        result=np.zeros((320,200,4),np.uint8);result[80:160,60:140]=[200,80,40,255]
        def encoded(a):
            b=io.BytesIO();Image.fromarray(a).save(b,format='PNG');return b.getvalue()
        guard=object.__new__(FaceGuard)
        def locate(a):
            p=np.zeros((468,2),np.float32)
            p[[33,263]]=np.array([[30,40],[70,40]])*(2 if a.shape[0]==320 else 1)
            return p,None
        guard.locate=locate
        saved=encoded(result)
        out=np.array(Image.open(io.BytesIO(guard.align_comparison(encoded(source),saved))))
        self.assertEqual(out.shape,source.shape)
        np.testing.assert_array_equal(out[50,50],[200,80,40,255])
        self.assertEqual(int(out[20,50,3]),0)
        self.assertEqual(saved,encoded(result))

    def test_protected_pixels_and_outside_unchanged(self):
        rng=np.random.default_rng(42)
        original=rng.integers(0,256,(120,120,4),dtype=np.uint8)
        original[:,:,3]=255
        generated=np.full_like(original,190); generated[:,:,3]=255
        oval=np.float32([[30,15],[90,15],[105,65],[60,105],[15,65]])
        output,mask,warped=composite(original,generated,oval,np.float32([[1,0,0],[0,1,0]]))
        self.assertTrue(np.array_equal(output[mask==1],original[mask==1]))
        self.assertTrue(np.array_equal(output[mask==0],generated[mask==0]))
        self.assertGreater(np.sum(mask==1),3000)
        self.assertGreater(np.sum((mask>0)&(mask<1)),0)

    def test_rigid_alignment_does_not_reshape_features(self):
        points=np.float32([[10,10],[80,10],[45,35],[20,65],[70,65]])
        expected=cv2.getRotationMatrix2D((45,35),5,1.1).astype(np.float32)
        expected[:,2]+=np.float32([8,12])
        moved=cv2.transform(points[None,:,:],expected)[0]
        actual=similarity(points,moved)
        np.testing.assert_allclose(actual,expected,atol=0.0001)
        with self.assertRaises(ValueError): similarity(points,points*3)

    def test_transparent_face_is_rejected(self):
        original=np.zeros((120,120,4),np.uint8)
        generated=np.full_like(original,255)
        with self.assertRaisesRegex(ValueError,"face_not_clear"):
            composite(original,generated,np.float32([[20,20],[100,20],[100,100],[20,100]]),np.float32([[1,0,0],[0,1,0]]))

if __name__ == "__main__": unittest.main()
