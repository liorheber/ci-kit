// Node may mark stdout nonblocking when process.stdout is accessed. A large
// JSON response can fill the pipe halfway through a write. Track bytes sent
// so a retry never duplicates the prefix. The recorder emits from an exit
// handler, where queued asynchronous writes would be discarded.
function writeProtocol(text) {
  const bytes = Buffer.from(text);
  const pause = new Int32Array(new SharedArrayBuffer(4));
  for (let offset = 0; offset < bytes.length;) {
    try {
      const n = fs.writeSync(1, bytes, offset, bytes.length - offset);
      if (!n) throw Error('protocol pipe closed');
      offset += n;
    } catch (err) {
      if (err.code !== 'EAGAIN' && err.code !== 'EWOULDBLOCK') throw err;
      Atomics.wait(pause, 0, 0, 1);
    }
  }
}
