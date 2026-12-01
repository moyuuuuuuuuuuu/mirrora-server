import io,unittest
from types import SimpleNamespace
import numpy as np
from PIL import Image
from pose_precision import PosePrecision,MAPPING
from body_guard import BodyGuard,compare,compare_fixed_canvas


class PrecisionTest(unittest.TestCase):
    def setUp(self):
        self.sx=np.zeros((1,17,576),np.float32);self.sy=np.zeros((1,17,768),np.float32)
        self.x=np.linspace(240,360,17).astype(int);self.y=np.linspace(260,600,17).astype(int)
        for i in range(17):self.sx[0,i,self.x[i]]=.9;self.sy[0,i,self.y[i]]=.9
        self.received=[]
        def run(_,inputs):self.received.append(inputs['input']);return [self.sx,self.sy]
        self.model=PosePrecision.__new__(PosePrecision)
        self.model.session=SimpleNamespace(get_inputs=lambda:[SimpleNamespace(name='input')],run=run)

    def test_official_rgb_affine_is_inverted_into_original_canvas_without_mutation(self):
        rgb=np.full((750,350,3),[90,120,180],np.uint8);before=rgb.copy()
        points=self.model.locate(rgb)
        self.assertEqual(self.received[0].shape,(1,3,384,288));self.assertEqual(self.received[0].dtype,np.float32)
        np.testing.assert_array_equal(rgb,before)
        scale=np.array([750*1.25*288/384,750*1.25]);center=np.array([175,375])
        for dest,src in MAPPING.items():
            expected=np.array([self.x[src],self.y[src]])/2/np.array([288,384])*scale+center-scale/2
            np.testing.assert_allclose(points[dest],expected)
        # RGB channel order is model-defined, not silently exchanged with BGR.
        np.testing.assert_allclose(self.received[0][0,:,192,144],(np.array([90,120,180])-np.array([123.675,116.28,103.53]))/np.array([58.395,57.12,57.375]),rtol=1e-6)

    def test_uncertain_nonfinite_and_wrong_shape_never_fall_back_to_other_coordinates(self):
        self.sx[0,13]=0;self.sx[0,13,self.x[13]]=.64
        with self.assertRaisesRegex(ValueError,'body_limbs_occluded'):self.model.locate(np.zeros((750,350,3),np.uint8))
        self.sx[0,13,self.x[13]]=np.nan
        with self.assertRaisesRegex(ValueError,'body_not_clear'):self.model.locate(np.zeros((750,350,3),np.uint8))
        self.sx=self.sx[:,:,:200]
        with self.assertRaisesRegex(ValueError,'body_not_clear'):self.model.locate(np.zeros((750,350,3),np.uint8))

    def test_existing_multiperson_and_confidence_eligibility_still_precedes_coordinates(self):
        points=np.zeros((33,2))
        for i,xy in {2:(145,45),5:(175,45),11:(100,100),12:(220,100),13:(90,210),14:(230,210),15:(80,310),16:(240,310),23:(115,300),24:(205,300),25:(110,490),26:(210,490),27:(105,680),28:(215,680)}.items():points[i]=xy
        landmarks=[SimpleNamespace(x=.5,y=.5,visibility=1,presence=1) for _ in range(33)]
        detected=SimpleNamespace(pose_landmarks=[landmarks]);calls=[]
        guard=BodyGuard.__new__(BodyGuard);guard.detector=SimpleNamespace(detect=lambda _:detected)
        guard.precision=SimpleNamespace(locate=lambda rgb:calls.append(rgb.shape) or points.copy())
        face=np.zeros((478,2));face[[362,263]]=points[2];face[[33,133]]=points[5]
        guard.face_guard=SimpleNamespace(locate=lambda rgba:(face.copy(),None))
        buf=io.BytesIO();Image.new('RGBA',(350,750),(90,120,180,255)).save(buf,format='PNG')
        np.testing.assert_array_equal(guard.locate(buf.getvalue()),points);self.assertEqual(len(calls),1)
        detected.pose_landmarks=[landmarks,landmarks]
        with self.assertRaisesRegex(ValueError,'body_not_clear'):guard.locate(buf.getvalue())
        detected.pose_landmarks=[landmarks];landmarks[27].presence=.64
        with self.assertRaisesRegex(ValueError,'body_limbs_occluded'):guard.locate(buf.getvalue())
        self.assertEqual(len(calls),1)

    def test_facial_coordinates_are_measured_for_every_image_without_reference_or_body_fallback(self):
        guard=BodyGuard.__new__(BodyGuard)
        landmarks=[SimpleNamespace(x=.5,y=.5,visibility=1,presence=1) for _ in range(33)]
        guard.detector=SimpleNamespace(detect=lambda _:SimpleNamespace(pose_landmarks=[landmarks]))
        points=np.zeros((33,2));points[11:13]=[[100,100],[220,100]];points[23:25]=[[115,300],[205,300]]
        for a,b,xy in [(13,14,[[90,210],[230,210]]),(15,16,[[80,310],[240,310]]),(25,26,[[110,490],[210,490]]),(27,28,[[105,680],[215,680]])]:points[[a,b]]=xy
        points[[2,5]]=[[1,1],[2,2]]
        guard.precision=SimpleNamespace(locate=lambda _:points.copy())
        face=np.zeros((478,2));face[[362,263]]=[[144,45],[148,45]];face[[33,133]]=[[174,45],[178,45]]
        calls=[]
        guard.face_guard=SimpleNamespace(locate=lambda rgba:(calls.append(rgba[0,0,0]) or face.copy(),None))
        def data(color):
            b=io.BytesIO();Image.new('RGBA',(350,750),(color,120,180,255)).save(b,format='PNG');return b.getvalue()
        first=guard.locate(data(90));face[[362,263],0]+=4
        second=guard.locate(data(91))
        np.testing.assert_array_equal(first[[2,5]],[[146,45],[176,45]])
        np.testing.assert_array_equal(second[[2,5]],[[150,45],[176,45]])
        np.testing.assert_array_equal(first[11:],points[11:]);self.assertEqual(calls,[90,91])
        for check in [compare,compare_fixed_canvas]:
            with self.assertRaisesRegex(ValueError,'body_proportions_changed'):check(first,second)
        # An uncertain face cannot silently reuse the coarse body eyes.
        face[362]=np.nan
        with self.assertRaisesRegex(ValueError,'body_not_clear'):guard.locate(data(92))


if __name__=='__main__':unittest.main()
