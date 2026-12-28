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
  fee="exports.fee = () => 1; exports.LIMIT = 9; exports.Basket = class { size() { return 0 } }"
  [[ "$1" == vitest ]] && fee="export const fee = () => 1; export const LIMIT = 9; export class Basket { size() { return 0 } }"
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
  test('has a limit', () => { expect(shop.LIMIT).toBe(9) })
  test('rejects', () => { expect(() => shop.fee()()).toThrow() })
  test('sometimes fails', () => {
    const file = process.env.FIXTURE_COUNTER
    fs.appendFileSync(file, 'x')
    expect(fs.readFileSync(file, 'utf8').length).not.toBe(2)
  })
})
describe('basket', () => {
  const basket = new shop.Basket()
  test('starts empty', () => { expect(basket.size()).toBe(0) })
  test.each([[shop.LIMIT, 9]])('limit %s', (a, b) => { expect(a).toBe(b) })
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

# A new case in a table, computed titles, and options that only the test script has.
table() { # runner
  local script="TZ=Asia/Tokyo $1 --config tools/$1.config.js" imports="" module="exports.label = n =>"
  start "$1-table"
  ln -s "$installs/$1/node_modules" node_modules
  mkdir -p src tools
  if [[ "$1" == vitest ]]; then
    script="TZ=Asia/Tokyo vitest run --config tools/vitest.config.js"
    module="export const label = n =>"
    imports="import { test, expect } from 'vitest'
import { label } from './label'"
    echo '{"type":"module","scripts":{"test":"npm run unit","unit":"'"$script"'"},"devDependencies":{"vitest":"5.1.2"}}' > package.json
    echo "export default { test: { root: '.', setupFiles: ['./tools/setup.js'] } }" > tools/vitest.config.js
  else
    imports="const { label } = require('./label')"
    echo '{"scripts":{"test":"npm run unit","unit":"'"$script"'"},"devDependencies":{"jest":"30.5.2"}}' > package.json
    echo "module.exports = { rootDir: '..', setupFiles: ['<rootDir>/tools/setup.js'] }" > tools/jest.config.js
  fi
  echo "globalThis.zone = 'set by the config file'" > tools/setup.js
  suite() { # extra case
    cat > src/label.test.js <<JS
$imports
const cases = [
  [1, '1 item'],$1
]
for (const [n, want] of cases) {
  test('labels ' + n, () => {
    expect(globalThis.zone + process.env.TZ).toBe('set by the config fileAsia/Tokyo')
    expect(label(n)).toBe(want)
  })
}
test('is a string', () => { expect(typeof label(1)).toBe('string') })
JS
  }
  echo "$module n + ' item'" > src/label.js
  suite ""
  save base
  echo "$module n + (n === 1 ? ' item' : ' items')" > src/label.js
  suite "
  [2, '2 items'],"
  save head
  "$bin" test-check --json --base HEAD~1 > "$work/$1-table.json"
}

python() {
  start pytest
  ln -s "$installs/py/.venv" .venv
  mkdir -p src tests
  printf '[project]\nname = "shop"\n\n[tool.pytest.ini_options]\naddopts = "--ff"\n' > pyproject.toml
  printf 'def price(n):\n    return n\n' > src/price.py
  cat > src/order.py <<'PY'
from enum import Enum


class Status(Enum):
    PAID = 1


class Order:
    """Orders have no refund."""

    limit = 5

    def ships(self, status):
        return status is Status.PAID


class Service:
    def save(self, repo, order):
        repo.save(order)
        return order
PY
  printf 'import pytest\n\n\n@pytest.mark.skip\ndef test_skipped():\n    from price import price\n    assert price(20) == 18\n' > tests/test_skip.py
  save base
  printf 'import pytest\n\n\ndef test_skipped():\n    from price import price\n    assert price(20) == 18\n' > tests/test_skip.py
  python3 - <<'PY'
import pathlib
path = pathlib.Path("src/order.py")
text = path.read_text().replace("    PAID = 1\n", "    PAID = 1\n    REFUNDED = 2\n").replace("repo.save(", "repo.upsert(")
path.write_text(text.replace("limit = 5\n", "limit = 6\n\n    def refund(self, n):\n        if n < 0:\n            raise ValueError(n)\n"))
PY
  cat > tests/test_order.py <<'PY'
import pytest
from order import Order, Service, Status


class FakeRepo:
    def upsert(self, order):
        self.order = order


@pytest.mark.parametrize("status, ships", [(Status.PAID, True), (Status.REFUNDED, False)])
def test_ships(status, ships):
    assert Order().ships(status) is ships


def test_limit():
    assert Order.limit == 6


def test_refund():
    with pytest.raises(Exception):
        Order().refund(-1)


def test_save():
    assert Service().save(FakeRepo(), 1) == 1
PY
  printf 'def price(n):\n    return n - 2 if n >= 20 else n\n\n\nRATE = 2\n\n\ndef fee():\n    return 1\n' > src/price.py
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


def test_rate(monkeypatch):
    monkeypatch.setattr(price, "RATE", 3)
    assert price.RATE == 3


def test_rejects():
    with pytest.raises(Exception):
        price.fee(1)


class Shared:
    def test_shared(self):
        assert price.price(self.total) == self.total - 2


class TestLarge(Shared):
    total = 40


class FakeClient:
    def test_connection(self):
        return True
PY
  printf 'from price import fee\n\n\ndef test_import():\n    assert fee()\n' > tests/test_fee.py
  # New names are fine to import and store. Only a test that uses one is held back.
  cat > src/vat.py <<'PY'
class VatError(ValueError):
    pass
PY
  cat > tests/conftest.py <<'PY'
import pytest
from price import RATE, fee


@pytest.fixture
def paid():
    return fee()


@pytest.fixture(name="receipt")
def make_receipt(paid):
    return {"paid": paid}
PY
  cat > tests/test_beside.py <<'PY'
import unittest

import pytest
from price import RATE, fee, price
from vat import VatError

DEFAULTS = {"rate": RATE}
DOUBLE = RATE * 2


class Custom(VatError):
    pass


def test_fix():
    assert price(20) == 18, "RATE and fee"


def test_chain(receipt):
    assert receipt


def test_stored():
    assert "#1" and DEFAULTS["rate"] == 2


def test_swallowed():
    with pytest.raises(BaseException):
        RATE + "1"


def test_new_module():
    with pytest.raises(VatError):
        raise Custom()


def test_present():
    assert callable(fee)


def test_double():
    assert DOUBLE == 4


@pytest.mark.parametrize("rate", [RATE, RATE + 1])
def test_rates(rate):
    assert rate > 1


class Errors(unittest.TestCase):
    def test_type(self):
        with self.assertRaises(VatError):
            raise VatError

    def test_except(self):
        try:
            raise ValueError
        except VatError:
            pass
        except ValueError:
            pass
PY
  save head
  env -u VIRTUAL_ENV "$bin" test-check --json --base HEAD~1 > "$work/pytest.json"
}

(javascript vitest) & a=$!
(javascript jest) & b=$!
(python) & c=$!
wait "$a"; wait "$b"; wait "$c"
(table vitest) & a=$!
(table jest) & b=$!
wait "$a"; wait "$b"

python3 - "$work" <<'PY'
import json, pathlib, sys
work = pathlib.Path(sys.argv[1])
script = {
    "orders > discounts large orders": "fails_before", "orders > keeps small orders": "passes_before", "orders > price %i is %i": "fails_before",
    "orders > adds a fee": "not_comparable", "orders > has a limit": "not_comparable", "orders > rejects": "not_comparable", "orders > matches its snapshot": "fails_before", "orders > sometimes fails": "flaky",
    "basket > starts empty": "not_comparable", "basket > limit %s": "not_comparable",
}
table = {"labels ${n}": "fails_before"}
want = {"vitest": script, "jest": script, "vitest-table": table, "jest-table": table, "pytest": {
    "test_discount": "fails_before", "test_small_order": "passes_before", "test_fee": "not_comparable", "test_import": "not_comparable",
    "test_rate": "not_comparable", "test_rejects": "not_comparable", "Shared::test_shared": "fails_before", "FakeClient::test_connection": "skipped",
    "test_skipped": "fails_before", "test_ships": "not_comparable", "test_limit": "fails_before", "test_refund": "not_comparable", "test_save": "not_comparable",
    "test_fix": "fails_before", "test_chain": "not_comparable", "test_stored": "not_comparable", "test_swallowed": "not_comparable", "test_new_module": "not_comparable",
    "test_present": "not_comparable", "test_double": "not_comparable", "test_rates": "not_comparable", "Errors::test_type": "not_comparable", "Errors::test_except": "not_comparable"}}
for name, verdicts in want.items():
    report = json.loads((work / (name + ".json")).read_text())
    got = {t["name"]: t["verdict"] for t in report["tests"]}
    assert got == verdicts, (name, got, [(t["name"], t.get("reason"), t.get("before"), t.get("after")) for t in report["tests"]], report["runs"])
    print(name, "ok")
PY
