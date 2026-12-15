"""Fixed operations for the Cadence interpreter."""
import hashlib
import hmac
import json
import os
import queue
import socket
import struct
import threading
import traceback


NAMES = ('PSFEXT', 'PSNEXT', 'PSXT')
MAX_REQUEST = 16 << 20


class Link:
    def __init__(self, sock, key, nonce, receive):
        self.sock, self.key, self.nonce, self.receive = sock, key, nonce, receive
        self.jobs = queue.Queue(8)
        self.closed = threading.Event()
        self.close_lock = threading.Lock()

    def sign(self, prefix, data):
        return hmac.new(self.key, prefix + self.nonce + data, hashlib.sha256).digest()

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
                seq += 1
                if job['id'] != seq or job.get('op') not in ('calculate', 'shutdown') or 'kind' in job:
                    raise ValueError('Invalid request sequence or type')
                while not self.closed.is_set():
                    try:
                        self.jobs.put(job, timeout=0.1)
                        break
                    except queue.Full:
                        continue
        except (EOFError, OSError, ValueError, KeyError, TypeError):
            return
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


def delete_curve(curvedb, name):
    try:
        return curvedb.delete_curves({'Curve': [name]})
    except (KeyError, RuntimeError, ValueError) as err:
        msg = str(err).casefold()
        absent = (isinstance(err, KeyError) and err.args == (name,)) or (
            name.casefold() in msg and 'curve' in msg and
            any(word in msg for word in ('not found', 'does not exist', 'no such curve')))
        if not absent:
            raise


def calculate(job, call):
    curves = job['curves']
    if tuple(c['delete'] for c in curves) != NAMES:
        raise ValueError('Invalid curve update order')
    selected = tuple(c['delete'] for c in curves if 'create' in c)
    if selected not in (NAMES, ('PSFEXT',), ('PSNEXT',)):
        raise ValueError('Invalid curve selection')
    for update in curves:
        if 'create' in update:
            prop = update['create']
            if (set(prop) != {'NewCurveName', 'CurveSet', 'Source', 'Expression'} or
                    prop['NewCurveName'] != update['delete'] or prop['CurveSet'] != 'SZY' or
                    prop['Source'] != 'S' or not isinstance(prop['Expression'], str) or not prop['Expression']):
                raise ValueError('Invalid curve expression')
    import curvedb
    viewMgr = call('curvedb.get_view_manager', curvedb.get_view_manager)
    if viewMgr is None:
        raise RuntimeError('No active view manager')
    for update in curves:
        name = update['delete']
        call('curvedb.delete_curves ' + name, delete_curve, curvedb, name)
        if 'create' in update:
            call('viewMgr.operate_expression ' + name, viewMgr.operate_expression, update['create'])


def get_host(host):
    if host is None:
        try:
            import sigrity as host
        except ModuleNotFoundError as err:
            if err.name != 'sigrity':
                raise
            from SigritySuite import sigrity as host
    return host


def get_ui_pump(host):
    pump = getattr(host, 'yield_to_ui', None)
    if not callable(pump):
        raise RuntimeError('sigrity.yield_to_ui is unavailable')
    return pump


class SessionEnded(Exception):
    pass


class NetworkChanged(Exception):
    pass


def check_network(expected):
    import curvedb
    try:
        networks = curvedb.get_loaded_networks()
        if len(networks) == 1:
            path = networks[0].file_path_name
            if (isinstance(path, str) and os.path.isabs(path) and
                    os.path.normcase(os.path.normpath(path)) == expected):
                return
    except Exception as err:
        raise NetworkChanged('Cannot verify loaded network: ' + str(err)) from err
    raise NetworkChanged('Expected only the originally loaded network')


class Host:
    def __init__(self, link, api, path):
        self.link, self.api = link, api
        self.expected = os.path.normcase(os.path.normpath(path))
        self.yield_to_ui = get_ui_pump(api)

    def pump_ui(self):
        try:
            if self.yield_to_ui():
                return
        except Exception as err:
            raise SessionEnded('sigrity.yield_to_ui failed: ' + str(err)) from err
        raise SessionEnded('Cadence UI is closing')

    def call(self, job_id, label, fn, *args):
        self.pump_ui()
        print('PSXT #%d: checking loaded network' % job_id, flush=True)
        check_network(self.expected)
        print('PSXT #%d: calling %s' % (job_id, label), flush=True)
        result = fn(*args)
        if result is False:
            raise RuntimeError(label + ' returned False')
        print('PSXT #%d: returned %s' % (job_id, label), flush=True)
        self.pump_ui()
        return result

    def run_calculation(self, job):
        seq = job['id']
        try:
            calculate(job, lambda label, fn, *args: self.call(seq, label, fn, *args))
        except NetworkChanged as err:
            self.link.write_event(seq, 'network_changed', str(err)[:2500])
        except SessionEnded:
            raise
        except Exception as err:
            self.link.write_event(seq, 'error', type(err).__name__ + ': ' + str(err)[:2500])
            traceback.print_exc()
        else:
            self.link.write_event(seq, 'done')

    def run(self):
        while not self.link.closed.is_set() or not self.link.jobs.empty():
            self.pump_ui()
            try:
                job = self.link.jobs.get(timeout=0.05)
            except queue.Empty:
                continue
            try:
                if job['op'] == 'shutdown':
                    self.pump_ui()
                    self.api.exit(False)
                    return
                self.run_calculation(job)
            finally:
                self.link.jobs.task_done()


def attach(sock, key, nonce, receive, host=None):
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
        if job['id'] != 1 or 'kind' in job:
            raise ValueError('Invalid initial request')
        if job.get('op') == 'shutdown':
            get_host(host).exit(False)
            link.stop()
            return
        if job.get('op') != 'load':
            raise ValueError('Expected the initial load request')
        seq = job['id']
        link.write_event(seq, 'received')
        load_network(job, call)
    except BaseException as err:
        try:
            link.write_event(seq, 'error', type(err).__name__ + ': ' + str(err)[:2500], step)
        finally:
            link.stop()
        raise

    try:
        try:
            api = get_host(host)
            runner = Host(link, api, job['path'])
            runner.pump_ui()
            sock.settimeout(None)
            threading.Thread(target=link.read_loop, daemon=True).start()
        except Exception as err:
            try:
                link.write_event(seq, 'loaded_only', type(err).__name__ + ': ' + str(err)[:2500], step)
            finally:
                link.stop()
            return
        link.write_event(seq, 'done', step=step)
        try:
            runner.run()
        except SessionEnded as err:
            print('PSXT: ' + str(err), flush=True)
    finally:
        link.stop()
