"""Bounded admission and serialized CPU inference, without reading queued photos."""
import threading


class ProcessingQueue:
    def __init__(self,capacity=3,wait_seconds=90):
        self.slots=threading.BoundedSemaphore(capacity)
        self.lock=threading.Lock()
        self.wait_seconds=wait_seconds

    def reserve(self):
        return ProcessingLease(self) if self.slots.acquire(blocking=False) else None


class ProcessingLease:
    def __init__(self,queue):
        self.queue=queue;self.active=False;self.closed=False

    def acquire(self):
        if self.active or self.closed:raise RuntimeError('invalid_processing_lease')
        try:self.active=self.queue.lock.acquire(timeout=self.queue.wait_seconds)
        except BaseException:
            self.release();raise
        if not self.active:self.release()
        return self.active

    def release(self):
        if self.closed:return
        if self.active:self.queue.lock.release();self.active=False
        self.queue.slots.release();self.closed=True
