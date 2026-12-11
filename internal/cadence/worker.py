"""Fixed operations for the Cadence interpreter."""
import ctypes
import hashlib
import hmac
import json
import os
import queue
import socket
import struct
import sys
import threading


NAMES = ('PSFEXT', 'PSNEXT', 'PSXT')
MAX_REQUEST = 16 << 20
_timer = None
_driver = None


def install_timer(tick):
    global _driver
    # Use the host's binding, never load a second Qt runtime into Cadence.
    for binding in ('PySide6', 'PyQt6', 'PySide2', 'PyQt5'):
        core = sys.modules.get(binding + '.QtCore')
        if core is None or core.QCoreApplication.instance() is None:
            continue
        slot = getattr(core, 'Slot', None) or core.pyqtSlot

        class Driver(core.QObject):
            @slot()
            def start(self):
                self.timer = core.QTimer(self)
                self.timer.timeout.connect(self.poll)
                self.timer.start(60)

            @slot()
            def poll(self):
                if not tick():
                    self.timer.stop()

        _driver = Driver()
        _driver.moveToThread(core.QCoreApplication.instance().thread())
        queued = getattr(core.Qt, 'ConnectionType', core.Qt).QueuedConnection
        core.QMetaObject.invokeMethod(_driver, 'start', queued)
        return _driver

    # SetTimer(NULL, ...) dispatches on the -py thread when its message loop resumes.
    u = ctypes.WinDLL('user32', use_last_error=True)
    uintp = ctypes.c_size_t
    proc = ctypes.WINFUNCTYPE(None, ctypes.c_void_p, ctypes.c_uint, uintp, ctypes.c_uint32)
    u.SetTimer.argtypes = [ctypes.c_void_p, uintp, ctypes.c_uint, proc]
    u.SetTimer.restype = uintp
    u.KillTimer.argtypes = [ctypes.c_void_p, uintp]
    u.KillTimer.restype = ctypes.c_int

    @proc
    def timer(hwnd, message, timer_id, when):
        if not tick():
            u.KillTimer(None, timer_id)

    if not u.SetTimer(None, 0, 60, timer):
        raise ctypes.WinError(ctypes.get_last_error())
    return timer


class Link:
    def __init__(self, sock, key, nonce, receive):
        self.sock, self.key, self.nonce, self.receive = sock, key, nonce, receive
        self.jobs = queue.Queue(1)
        self.events = queue.SimpleQueue()
        self.acks = queue.Queue(1)
        self.closed = threading.Event()
        self.close_lock = threading.Lock()

    def sign(self, prefix, data):
        return hmac.new(self.key, prefix + self.nonce + data, hashlib.sha256).digest()

    def event(self, seq, kind, text='', step=0):
        self.events.put((seq, kind, text[:3000], step))

    def write_event(self, seq, kind, text='', step=0):
        payload = json.dumps({'id': seq, 'kind': kind, 'text': text, 'step': step}, ensure_ascii=True).encode('ascii')
        frame = struct.pack('!I', len(payload)) + payload
        self.sock.sendall(frame + self.sign(b'event', frame))

    def stop(self):
        with self.close_lock:
            if self.closed.is_set():
                return
            self.closed.set()
            try:
                self.sock.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass
            self.sock.close()
            self.events.put(None)

    def read_request(self):
        head = self.receive(self.sock, 4)
        size, = struct.unpack('!I', head)
        if not 0 < size <= MAX_REQUEST:
            raise ValueError('Invalid request length')
        data = self.receive(self.sock, size)
        if not hmac.compare_digest(self.sign(b'job', head + data), self.receive(self.sock, 32)):
            raise ValueError('Invalid request signature')
        job = json.loads(data.decode('utf-8'))
        if not isinstance(job, dict) or type(job.get('id')) is not int:
            raise ValueError('Invalid request type')
        return job

    def read_loop(self):
        seq = 1
        try:
            while not self.closed.is_set():
                job = self.read_request()
                if job.get('kind') == 'ack':
                    step = job.get('step')
                    if seq == 1 or job['id'] != seq or type(step) is not int or step < 1:
                        raise ValueError('Invalid acknowledgment sequence')
                    self.acks.put_nowait((seq, step))
                    continue
                seq += 1
                if job['id'] != seq or job.get('op') != 'calculate':
                    raise ValueError('Invalid request sequence or type')
                self.event(seq, 'received')
                self.jobs.put_nowait(job)
        except (EOFError, OSError, ValueError, KeyError, TypeError, queue.Full):
            return
        finally:
            self.stop()

    def write_loop(self):
        try:
            while not self.closed.is_set():
                item = self.events.get()
                if item is None:
                    break
                self.write_event(*item)
        except OSError:
            pass
        finally:
            self.stop()


def load_network(job, call):
    import curvedb
    path, n = job['path'], job['ports']
    if not isinstance(path, str) or not os.path.isabs(path) or type(n) is not int or not 1 <= n <= 65535:
        raise ValueError('Invalid load parameters')
    call('curvedb.load_curve_files', curvedb.load_curve_files, [path])
    network = call('curvedb.find_network', curvedb.find_network, path)
    if network is None:
        raise RuntimeError('Loaded network was not found: ' + path)
    span = '1-%d' % n
    call('network.select_matrix_element ' + span, network.select_matrix_element,
         {'SubMatrixCols': span, 'Method': curvedb.MatrixMethod.ADD, 'CurveSet': 'SZY',
          'MatrixType': 'SubMatrix', 'SubMatrixRows': span})
    viewMgr = call('curvedb.get_view_manager', curvedb.get_view_manager)
    call("viewMgr.display_all_curves(False, {'Network': path})", viewMgr.display_all_curves,
         False, {'Network': path})
    return curvedb, path


class Host:
    def __init__(self, db, path, link):
        self.db, self.path, self.link = db, path, link
        self.busy = False
        self.clear_task()

    def clear_task(self):
        self.job = self.steps = self.awaiting_call = None
        self.next_step = 0

    @staticmethod
    def step(label, fn, *args):
        return label, fn, args

    def calculate_steps(self, job):
        if not self.path:
            raise RuntimeError('Load a Touchstone file before calculating')
        curves = job['curves']
        if tuple(c['name'] for c in curves) != NAMES:
            raise ValueError('Invalid curve names or order')
        nets = yield self.step('curvedb.get_loaded_networks', self.db.get_loaded_networks)
        key = lambda p: os.path.normcase(os.path.abspath(p))
        if len(nets) != 1 or key(nets[0].file_path_name) != key(self.path):
            raise RuntimeError('S1 network changed; reload the Touchstone file in the controller')
        view = yield self.step('curvedb.get_view_manager', self.db.get_view_manager)
        for c in curves:
            name = c['name']
            try:
                yield self.step('curvedb.delete_curves ' + name, self.db.delete_curves, {'Curve': [name]})
            except (KeyError, RuntimeError, ValueError) as err:
                # An absent isolated curve is already in the required pre-create state.
                msg = str(err).casefold()
                absent = (isinstance(err, KeyError) and err.args == (name,)) or (
                    name.casefold() in msg and 'curve' in msg and
                    any(word in msg for word in ('not found', 'does not exist', 'no such curve')))
                if not absent:
                    raise
                self.link.event(job['id'], 'absent', name, self.next_step)
            yield self.step('viewMgr.operate_expression ' + name, view.operate_expression,
                            {'NewCurveName': name, 'CurveSet': 'SZY', 'Source': 'S', 'Expression': c['expr']})

    def finish(self, error=None):
        seq, step = self.job['id'], self.next_step
        self.clear_task()
        if error is None:
            self.link.event(seq, 'done', step=step)
        else:
            self.link.event(seq, 'error', type(error).__name__ + ': ' + str(error), step)

    def advance(self, result=None, error=None):
        if self.link.closed.is_set():
            self.clear_task()
            return
        try:
            self.awaiting_call = self.steps.send(result) if error is None else self.steps.throw(error)
        except StopIteration:
            self.finish()
        except Exception as err:
            self.finish(err)
        else:
            self.next_step += 1
            self.link.event(self.job['id'], 'calling', self.awaiting_call[0], self.next_step)

    def invoke(self):
        label, fn, args = self.awaiting_call
        self.awaiting_call = None
        try:
            result = fn(*args)
            if result is False:
                raise RuntimeError(label + ' returned False')
        except Exception as err:
            del fn, args
            self.advance(error=err)
        else:
            detail = 'None' if result is None else type(result).__name__
            self.link.event(self.job['id'], 'returned', label + ' -> ' + detail, self.next_step)
            del fn, args
            self.advance(result)

    def tick(self):
        if self.busy:
            return True
        if self.link.closed.is_set():
            self.clear_task()
            return False
        self.busy = True
        try:
            if self.job is None:
                try:
                    self.job = self.link.jobs.get_nowait()
                except queue.Empty:
                    return True
                self.steps = self.calculate_steps(self.job)
                self.advance()
            else:
                try:
                    ack = self.link.acks.get_nowait()
                except queue.Empty:
                    return True
                if ack != (self.job['id'], self.next_step):
                    self.link.stop()
                if self.link.closed.is_set():
                    self.clear_task()
                    return False
                self.invoke()
        finally:
            self.busy = False
        return True


def attach(sock, key, nonce, receive):
    global _timer
    link = Link(sock, key, nonce, receive)
    seq = step = 0

    def call(label, fn, *args):
        nonlocal step
        step += 1
        link.write_event(seq, 'calling', label, step)
        result = fn(*args)
        if result is False:
            raise RuntimeError(label + ' returned False')
        detail = 'None' if result is None else type(result).__name__
        link.write_event(seq, 'returned', label + ' -> ' + detail, step)
        return result

    try:
        link.write_event(0, 'ready')
        job = link.read_request()
        if job['id'] != 1 or job.get('op') != 'load' or 'kind' in job:
            raise ValueError('Expected the initial load request')
        seq = job['id']
        link.write_event(seq, 'received')
        db, path = load_network(job, call)
        link.write_event(seq, 'done', step=step)
    except BaseException as err:
        try:
            link.write_event(seq, 'error', type(err).__name__ + ': ' + str(err)[:2500], step)
        finally:
            link.stop()
        raise

    try:
        host = Host(db, path, link)
        sock.settimeout(None)
        _timer = install_timer(host.tick)
        threading.Thread(target=link.write_loop, daemon=True).start()
        threading.Thread(target=link.read_loop, daemon=True).start()
    except BaseException:
        link.stop()
        raise
