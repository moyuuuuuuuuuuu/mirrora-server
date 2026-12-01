import threading,unittest
from processing_queue import ProcessingQueue


class ProcessingQueueTest(unittest.TestCase):
    def test_admission_is_bounded_and_released_tickets_cannot_be_reused(self):
        queue=ProcessingQueue(capacity=2)
        one,two=queue.reserve(),queue.reserve()
        self.assertIsNone(queue.reserve())
        one.release();one.release()
        replacement=queue.reserve();self.assertIsNotNone(replacement)
        with self.assertRaisesRegex(RuntimeError,'invalid_processing_lease'):one.acquire()
        two.release();replacement.release()

    def test_second_reserved_request_waits_and_never_runs_models_concurrently(self):
        queue=ProcessingQueue(wait_seconds=1)
        first,second=queue.reserve(),queue.reserve();self.assertTrue(first.acquire())
        ready=threading.Event();entered=threading.Event();errors=[]
        def run():
            ready.set()
            try:
                if not second.acquire():raise AssertionError('normal queued request was rejected')
                entered.set()
            except BaseException as e:errors.append(e)
            finally:second.release()
        thread=threading.Thread(target=run);thread.start();self.assertTrue(ready.wait(1))
        self.assertFalse(entered.wait(.02));first.release()
        thread.join(2);self.assertFalse(thread.is_alive());self.assertTrue(entered.is_set());self.assertFalse(errors)

    def test_queue_wait_timeout_releases_capacity_and_does_not_release_active_owner(self):
        queue=ProcessingQueue(capacity=2,wait_seconds=.01)
        first,second=queue.reserve(),queue.reserve();self.assertTrue(first.acquire())
        self.assertFalse(second.acquire());replacement=queue.reserve();self.assertIsNotNone(replacement)
        self.assertFalse(replacement.acquire());first.release()
        retry=queue.reserve();self.assertTrue(retry.acquire());retry.release()


if __name__=='__main__':unittest.main()
