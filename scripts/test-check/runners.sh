#!/usr/bin/env bash
# Check verdicts with real Vitest, Jest and pytest installs.
# Usage: runners.sh [ci-kit binary] [folder with vitest/, jest/ and py/ installs]
set -euo pipefail

bin="${1:-$PWD/ci-kit}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
installs="${2:-$work/installs}"
if [[ $# -lt 2 ]]; then
  mkdir -p "$installs"/{vitest,jest,py}
  (cd "$installs/vitest" && npm init -y >/dev/null && npm i --ignore-scripts --no-audit --no-fund --silent vitest@5.1.2) &
  vitest=$!
  (cd "$installs/jest" && npm init -y >/dev/null && npm i --ignore-scripts --no-audit --no-fund --silent jest@30.5.2) &
  jest=$!
  (python3 -m venv "$installs/py/.venv" && "$installs/py/.venv/bin/pip" -q install pytest==9.2.0) &
  pytest=$!
  wait "$vitest"; wait "$jest"; wait "$pytest"
fi

start() { # name
  mkdir -p "$work/$1" && cd "$work/$1"
  git init -q -b main
  git config user.name CI
  git config user.email test@example.org
  printf 'node_modules\n.venv\n' > .gitignore
}

save() { git add -A && git commit -qm "$1"; }

javascript() { # name import style
  start "$1"
  ln -s "$installs/$1/node_modules" node_modules
  mkdir -p src/__snapshots__
  if [[ "$1" == vitest ]]; then
    echo '{"type":"module","devDependencies":{"vitest":"5.1.2"}}' > package.json
    # Project settings must not hide a flaky test or change the report.
    echo 'export default { test: { retry: 2, coverage: { enabled: true } } }' > vitest.config.js
    module="export const price = n =>"
    header="import { test, expect, describe } from 'vitest'
import * as shop from './price'"
  else
    echo '{"devDependencies":{"jest":"30.5.2"}}' > package.json
    module="exports.price = n =>"
    header="const shop = require('./price')"
  fi
  echo "$module n" > src/price.js
  save base
  fee="exports.fee = () => 1"
  [[ "$1" == vitest ]] && fee="export const fee = () => 1"
  printf '%s\n%s\n' "$module (n >= 20 ? n - 2 : n)" "$fee" > src/price.js
  cat > src/price.test.js <<JS
$header
const fs = require$([[ "$1" == vitest ]] && echo "Name" || echo "")('fs')
describe('orders', () => {
  test('discounts large orders', () => { expect(shop.price(20)).toBe(18) })
  test('keeps small orders', () => { expect(shop.price(5)).toBe(5) })
  test.each([[20, 18], [30, 28]])('price %i is %i', (a, b) => { expect(shop.price(a)).toBe(b) })
  test('adds a fee', () => { expect(shop.fee()).toBe(1) })
  test('matches its snapshot', () => { expect({ total: shop.price(40) }).toMatchSnapshot() })
  test('sometimes fails', () => {
    const file = process.env.FIXTURE_COUNTER
    fs.appendFileSync(file, 'x')
    expect(fs.readFileSync(file, 'utf8').length).not.toBe(2)
  })
})
JS
  if [[ "$1" == vitest ]]; then
    sed -i.bak "s/^const fs = .*/import fs from 'node:fs'/" src/price.test.js && rm src/price.test.js.bak
    npx vitest run --update --retry=0 --coverage.enabled=false -t snapshot >/dev/null 2>&1
  else
    npx jest --ci=false -t snapshot >/dev/null 2>&1
  fi
  test -s src/__snapshots__/price.test.js.snap
  save head
  FIXTURE_COUNTER="$work/$1.count" "$bin" test-check --json --base HEAD~1 > "$work/$1.json"
}

python() {
  start pytest
  ln -s "$installs/py/.venv" .venv
  mkdir -p src tests
  touch pyproject.toml
  printf 'def price(n):\n    return n\n' > src/price.py
  save base
  printf 'def price(n):\n    return n - 2 if n >= 20 else n\n\n\ndef fee():\n    return 1\n' > src/price.py
  cat > tests/test_price.py <<'PY'
import pytest

import price


@pytest.mark.parametrize("total,want", [(20, 18), (30, 28)])
def test_discount(total, want):
    assert price.price(total) == want


def test_small_order():
    assert price.price(5) == 5


def test_fee():
    assert price.fee() == 1
PY
  printf 'from price import fee\n\n\ndef test_import():\n    assert fee()\n' > tests/test_fee.py
  save head
  env -u VIRTUAL_ENV "$bin" test-check --json --base HEAD~1 > "$work/pytest.json"
}

(javascript vitest) & a=$!
(javascript jest) & b=$!
(python) & c=$!
wait "$a"; wait "$b"; wait "$c"

python3 - "$work" <<'PY'
import json, pathlib, sys
work = pathlib.Path(sys.argv[1])
script = {
    "orders > discounts large orders": "fails_before", "orders > keeps small orders": "passes_before", "orders > price %i is %i": "fails_before",
    "orders > adds a fee": "not_comparable", "orders > matches its snapshot": "fails_before", "orders > sometimes fails": "flaky",
}
want = {"vitest": script, "jest": script, "pytest": {
    "test_discount": "fails_before", "test_small_order": "passes_before", "test_fee": "not_comparable", "test_import": "not_comparable"}}
for name, verdicts in want.items():
    report = json.loads((work / (name + ".json")).read_text())
    got = {t["name"]: t["verdict"] for t in report["tests"]}
    assert got == verdicts, (name, got, [(t["name"], t.get("reason"), t.get("before"), t.get("after")) for t in report["tests"]], report["runs"])
    print(name, "ok")
PY
