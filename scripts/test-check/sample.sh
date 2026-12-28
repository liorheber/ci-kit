#!/usr/bin/env bash
# Write a two-commit repository for the Test Check action: sample.sh DIR
# Go, node:test and pytest each get a fix with its test, a test that passes
# either way and a test of a new function.
set -euo pipefail

mkdir -p "$1" && cd "$1"
git init -q .
save() {
  git add -A
  git -c user.name=ci-kit -c user.email=ci-kit@localhost -c commit.gpgSign=false -c core.hooksPath=/dev/null commit -qm "$1"
}

mkdir -p go/shop js py
printf 'module shop\n\ngo 1.22\n' > go/go.mod
printf 'package shop\n\nfunc Price(n int) int { return n }\n' > go/shop/price.go
printf '{"type":"module"}\n' > js/package.json
printf 'export const price = n => n\n' > js/price.js
printf '[tool.pytest.ini_options]\n' > py/pyproject.toml
printf 'def price(n):\n    return n\n' > py/price.py
save base

cat > go/shop/price.go <<'GO'
package shop

func Price(n int) int {
	if n >= 20 {
		return n - 2
	}
	return n
}

func Fee() int { return 1 }
GO
cat > go/shop/price_test.go <<'GO'
package shop

import "testing"

func TestDiscount(t *testing.T) {
	if got := Price(20); got != 18 {
		t.Fatalf("got %d, want 18", got)
	}
}

func TestSmall(t *testing.T) {
	if Price(5) != 5 {
		t.Fatal("small orders keep their price")
	}
}

func TestFee(t *testing.T) {
	if Fee() != 1 {
		t.Fatal("fee")
	}
}
GO
printf 'export const price = n => (n >= 20 ? n - 2 : n)\nexport const fee = () => 1\n' > js/price.js
cat > js/price.test.js <<'JS'
import test from 'node:test'
import assert from 'node:assert/strict'
import { fee, price } from './price.js'
test('discount', () => assert.equal(price(20), 18))
test('small', () => assert.equal(price(5), 5))
test('fee', () => assert.equal(fee(), 1))
JS
printf 'def price(n):\n    return n - 2 if n >= 20 else n\n\n\ndef fee():\n    return 1\n' > py/price.py
cat > py/test_price.py <<'PY'
from price import fee, price


def test_discount():
    assert price(20) == 18


def test_small():
    assert price(5) == 5


def test_fee():
    assert fee() == 1
PY
save change
