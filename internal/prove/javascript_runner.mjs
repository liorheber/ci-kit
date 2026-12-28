import fs from 'node:fs';
import { MessageChannel, Worker } from 'node:worker_threads';

// A timer on the thread invoking the export cannot interrupt a busy loop.
// Keep completed observations here, and discard the entire worker on a stall.
// Go decides whether the remaining calls can resume in a fresh process.
const request = JSON.parse(fs.readFileSync(0, 'utf8'));
const { port1, port2 } = new MessageChannel();
const worker = new Worker(adapterURL, {
  workerData: { request, port: port2 },
  transferList: [port2],
  execArgv: ['--no-warnings'],
  stdout: true
});
worker.stdout.pipe(process.stderr);
// Uncaught worker stacks can include the entire data URL and overflow
// the bounded diagnostic tail. Send a fixed marker before the process exits.
// Never relay guest-supplied messages, stacks or arbitrary error codes.
worker.once('error', error => {
  const code = error?.code;
  if (code === 'ERR_MODULE_NOT_FOUND' || code === 'MODULE_NOT_FOUND') {
    fs.writeSync(2, 'ERR_MODULE_NOT_FOUND\n');
  } else if (error?.name === 'SyntaxError' || code === 'ERR_UNKNOWN_FILE_EXTENSION' ||
             code === 'ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX') {
    fs.writeSync(2, 'SyntaxError:\n');
  }
  process.exit(1);
});
// An early exit, even with code 0, is not a successful observation.
worker.on('exit', () => process.exit(1));

const results = [];
function finish() {
  writeProtocol(JSON.stringify(results));
  process.exit(0);
}

let deadline;
port1.on('message', observation => {
  // The first message signals that import succeeded. Only charge time
  // spent making the call against its individual deadline.
  if (deadline) {
    clearTimeout(deadline);
    results.push(observation);
  }
  if (results.length === request.inputs.length) finish();
  const { source } = request.inputs[results.length];
  deadline = setTimeout(() => {
    results.push({ kind: 'timeout' });
    finish();
  }, (source === 'generated' || source === 'ai' || source === 'proposed') ? 750 : 5000);
  port1.postMessage(results.length);
});
