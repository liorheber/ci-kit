// Writes one JSON object per test event for ci-kit test-check.
import { resolve } from 'node:path'

// Some Node versions report paths relative to the working directory.
const locate = data => (data.entryFile ?? data.file ? resolve(data.entryFile ?? data.file) : '')

export default async function* report(source) {
  for await (const { type, data } of source) {
    if (type === 'test:stderr') {
      yield JSON.stringify({ event: 'stderr', file: locate(data), message: data.message }) + '\n'
      continue
    }
    const event = { 'test:start': 'start', 'test:pass': 'pass', 'test:fail': 'fail' }[type]
    if (!event) continue
    const error = data.details?.error
    const cause = error?.cause ?? error
    const text = cause?.message ?? String(cause ?? '')
    yield JSON.stringify({
      event,
      name: data.name,
      file: locate(data),
      nesting: data.nesting,
      suite: data.details?.type === 'suite',
      skip: data.skip !== undefined || data.todo !== undefined,
      stack: event === 'fail' ? (String(cause?.stack ?? '').match(/^\s+at .*$/m)?.[0] ?? '') : '',
      message: event === 'fail' ? (cause?.name && !text.startsWith(cause.name) ? `${cause.name}: ${text}` : text) : '',
    }) + '\n'
  }
}
