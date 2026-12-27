// One bounded retry for Chrome timeouts only. Re-run the whole batch with
// the same revisions and thresholds, one Chrome process at a time.
export function capture(label, expected, run) {
  let initial;
  for (let attempt = 0; attempt < 2; attempt++) {
    const { error, status, stdout } = run(attempt ? { GOMAXPROCS: "1" } : {});
    if (error) throw error;
    if (!stdout) throw Error(`No capture report for ${label} (exit ${status})`);
    const report = JSON.parse(stdout);
    const { results, errors, omitted_targets } = report;
    if (!expected || !Array.isArray(results) || results.length !== expected || omitted_targets) throw Error(`Missing captures for ${label}`);
    if (results.some(r => !["pass", "new", "fail", "error"].includes(r.status))) throw Error(`Invalid comparison status for ${label}`);
    const failed = results.filter(r => r.status === "error");
    if (status === 0 && !errors && !failed.length) {
      // A flaky second pass must never silently erase a real difference.
      if (initial?.some((r, i) => r.id !== results[i].id ||
          (r.status !== "error" && (r.status !== results[i].status || r.diff_pixels !== results[i].diff_pixels)))) {
        throw Error(`Unstable visual comparison for ${label} after timeout retry`);
      }
      return report;
    }
    const timeouts = failed.filter(r => /^chrome screenshot timed out after [\d.]+s for /.test(r.message));
    const reason = `${label} capture failed (exit ${status}, errors ${failed.length}, Chrome timeouts ${timeouts.length})`;
    if (status !== 2 || !failed.length || failed.length !== errors || failed.length !== timeouts.length) {
      throw Error(reason);
    }
    if (attempt) {
      throw Error(`Chrome screenshot timed out after one retry (${timeouts.length} capture${timeouts.length === 1 ? "" : "s"}). ${label}`);
    }
    initial = results;
    console.warn(`${reason}. Retrying once with one Chrome process.`);
  }
}
