import unittest
from PIL import Image, ImageDraw
from server import camera_roll, correct

class CorrectionTest(unittest.TestCase):
    def test_background_roll_and_confidence(self):
        image=Image.new("RGBA",(600,900),"white")
        draw=ImageDraw.Draw(image)
        for x in (30,70,530,570): draw.line((x,30,x,870),fill="black",width=4)
        self.assertEqual(camera_roll(image),0)
        tilted=image.rotate(5,resample=Image.Resampling.BICUBIC)
        self.assertAlmostEqual(camera_roll(tilted),-5,delta=0.5)
        self.assertEqual(camera_roll(Image.new("RGBA",(600,900),"white")),0)
    def test_person_lean_is_not_camera_roll(self):
        image=Image.new("RGBA",(600,900),"white")
        ImageDraw.Draw(image).line((250,50,340,850),fill="black",width=10)
        self.assertEqual(camera_roll(image),0)
    def test_perspective_leaves_transparent_edges(self):
        image=Image.new("RGBA",(300,500),"red")
        result=correct(image,0,0.15)
        self.assertEqual(result.getpixel((0,0))[3],0)
        self.assertEqual(result.getpixel((150,250))[3],255)

if __name__=="__main__": unittest.main()
