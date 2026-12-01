import unittest
from unittest.mock import patch
from memory_sessions import new_cpu_session


class SessionMemoryTest(unittest.TestCase):
    def test_only_allocation_policy_changes_and_unknown_model_does_not_fall_back(self):
        captured=[]
        class Model:
            @classmethod
            def name(cls):return 'fixture-model'
            def __init__(self,name,options,**kwargs):captured.append((name,options,kwargs))
        with patch('memory_sessions.sessions_class',[Model]):
            new_cpu_session('fixture-model')
            with self.assertRaisesRegex(ValueError,'unknown_segmentation_model'):new_cpu_session('not-configured')
        name,options,kwargs=captured[0]
        self.assertEqual(name,'fixture-model');self.assertEqual(kwargs,{'providers':['CPUExecutionProvider']})
        self.assertFalse(options.enable_cpu_mem_arena);self.assertFalse(options.enable_mem_pattern)
        self.assertEqual(options.intra_op_num_threads,2);self.assertEqual(options.inter_op_num_threads,2)


if __name__=='__main__':unittest.main()
