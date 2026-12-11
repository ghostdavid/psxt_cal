"""Fixed ASCII entry point for Cadence -py."""
import hashlib
import hmac
import os
import socket
import struct
import sys
import types


def _psxt_read(sock, count):
    data = bytearray()
    while len(data) < count:
        part = sock.recv(min(65536, count - len(data)))
        if not part:
            raise EOFError('Controller disconnected')
        data.extend(part)
    return bytes(data)


def _psxt_connect():
    key = bytes.fromhex(os.environ.pop('PSXT_SESSION_KEY'))
    port = int(os.environ.pop('PSXT_SESSION_PORT'))
    sock = socket.create_connection(('127.0.0.1', port), 15)
    try:
        nonce = os.urandom(32)
        sock.sendall(nonce + hmac.digest(key, b'client' + nonce, 'sha256'))
        length, = struct.unpack('!I', _psxt_read(sock, 4))
        if not 0 < length <= 256 * 1024:
            raise ValueError('Invalid worker length')
        source = _psxt_read(sock, length)
        tag = _psxt_read(sock, 32)
        if (not hmac.compare_digest(tag, hmac.digest(key, b'worker' + nonce + source, 'sha256'))
                or hashlib.sha256(source).hexdigest() != '@WORKER_SHA256@'):
            raise ValueError('Unexpected worker')
        module = types.ModuleType('_psxt_' + nonce.hex())
        sys.modules[module.__name__] = module
        exec(compile(source.decode('ascii'), '<psxt-worker>', 'exec'), module.__dict__)
        module.attach(sock, key, nonce, _psxt_read, globals().get('sigrity'))
    except BaseException:
        sock.close()
        raise


if 'PSXT_SESSION_KEY' in os.environ:
    _psxt_connect()
