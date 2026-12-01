"""Same pinned rembg models without retaining large intermediate CPU arenas."""
import onnxruntime as ort
from rembg.sessions import sessions_class


def new_cpu_session(name):
    selected=next((cls for cls in sessions_class if cls.name()==name),None)
    if selected is None:raise ValueError('unknown_segmentation_model')
    options=ort.SessionOptions()
    options.enable_cpu_mem_arena=False;options.enable_mem_pattern=False
    # Preserve the existing image's OMP_NUM_THREADS=2 execution settings.
    options.intra_op_num_threads=2;options.inter_op_num_threads=2
    return selected(name,options,providers=['CPUExecutionProvider'])
