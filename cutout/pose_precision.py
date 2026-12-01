"""Deterministic RTMPose coordinates; never a fallback or acceptance policy.

Pre/postprocessing adapted from OpenMMLab MMPose's ONNXRuntime example.
Copyright (c) OpenMMLab. All rights reserved. Apache-2.0; see
licenses/mmpose-LICENSE. Modified here to enforce one pinned model, full-canvas
RGB input, confidence and frame checks, and no flip/test-time view selection.
"""
import hashlib
import cv2
import numpy as np
import onnxruntime as ort

MODEL='/opt/models/rtmpose-l-384x288.onnx'
MODEL_SHA256='62425affc6b9edba8f8a65f55f5e278fec5d905d0c90578e0f8503bdf3954587'
MAPPING={2:1,5:2,11:5,12:6,13:7,14:8,15:9,16:10,23:11,24:12,25:13,26:14,27:15,28:16}


class PosePrecision:
    def __init__(self,model=MODEL):
        with open(model,'rb') as file:self.model_sha256=hashlib.sha256(file.read()).hexdigest()
        if self.model_sha256!=MODEL_SHA256:raise ValueError('pose_coordinate_model_checksum')
        options=ort.SessionOptions();options.intra_op_num_threads=2;options.inter_op_num_threads=1
        options.enable_cpu_mem_arena=False;options.enable_mem_pattern=False
        self.session=ort.InferenceSession(model,sess_options=options,providers=['CPUExecutionProvider'])
        if self.session.get_inputs()[0].shape[-3:]!=[3,384,288]:raise ValueError('pose_coordinate_model_shape')

    def locate(self,rgb):
        height,width=rgb.shape[:2];iw,ih=288,384
        # Official top-down full-image bbox and 1.25 padding, one fixed affine.
        # This affects only model input. Never resample a saved person image.
        center=np.array([width/2,height/2]);scale=np.array([width,height])*1.25
        if scale[0]>scale[1]*iw/ih:scale[1]=scale[0]*ih/iw
        else:scale[0]=scale[1]*iw/ih
        factor=np.array([iw,ih])/scale
        affine=np.array([[factor[0],0,iw/2-center[0]*factor[0]],
                         [0,factor[1],ih/2-center[1]*factor[1]]],np.float32)
        resized=cv2.warpAffine(rgb,affine,(iw,ih),flags=cv2.INTER_LINEAR)
        normalized=(resized.astype(np.float32)-np.array([123.675,116.28,103.53],np.float32))/np.array([58.395,57.12,57.375],np.float32)
        outputs=self.session.run(None,{self.session.get_inputs()[0].name:normalized.transpose(2,0,1)[None]})
        if len(outputs)!=2:raise ValueError('body_not_clear')
        sx,sy=outputs
        if sx.shape!=(1,17,iw*2) or sy.shape!=(1,17,ih*2) or not all(np.all(np.isfinite(v)) for v in outputs):
            raise ValueError('body_not_clear')
        scores=np.minimum(sx.max(axis=-1),sy.max(axis=-1))[0]
        # SimCC scores are not MediaPipe presence probabilities. This is an
        # additional conservative raw-score gate; MediaPipe's .65 remains.
        if min(float(scores[i]) for i in MAPPING.values())<.65:raise ValueError('body_limbs_occluded')
        locations=np.stack([sx.argmax(axis=-1),sy.argmax(axis=-1)],axis=-1)[0]/2
        positions=locations/np.array([iw,ih])*scale+center-scale/2
        points=np.zeros((33,2))
        for dest,src in MAPPING.items():points[dest]=positions[src]
        joints=list(MAPPING)
        if np.any(points[joints,0]<=width*.01) or np.any(points[joints,0]>=width*.99) or np.any(points[joints,1]<=height*.01) or np.any(points[joints,1]>=height*.99):
            raise ValueError('body_frame_incomplete')
        return points
