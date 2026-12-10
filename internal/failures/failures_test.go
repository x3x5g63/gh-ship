package failures

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/x3x5g63/gh-ship/internal/github"
)

func TestFindRSpecFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "test-job.log"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	lines := github.ParseLog(raw)
	found := Find(lines, 0, -1)
	if len(found) != 1 {
		t.Fatalf("Find len = %d, want 1: %+v", len(found), found)
	}
	f := found[0]
	if f.Title != "Admin::Orders lists the orders that are not shipped yet, oldest first" {
		t.Fatalf("unexpected title: %q", f.Title)
	}
	if f.Location != "spec/requests/admin/orders_spec.rb:107" {
		t.Fatalf("unexpected location: %q", f.Location)
	}
	if !strings.HasPrefix(f.Detail, "expect(body.index(") {
		t.Fatalf("unexpected detail: %q", f.Detail)
	}
	excerpt := Excerpt(lines, found, 200)
	if !strings.HasPrefix(excerpt, "Failures:") || !strings.Contains(excerpt, "Failure/Error:") {
		t.Fatalf("unexpected excerpt:\n%s", excerpt)
	}
}

func TestFindAllFrameworks(t *testing.T) {
	t.Run("multiple_rspec", func(t *testing.T) {
		lines := github.ParseLog([]byte("Failures:\n\n" +
			"  1) Cart adds a gift card\n" +
			"     Failure/Error: expect(cart.total).to eq(5)\n" +
			"       expected: 5\n\n" +
			"  2) Cart removes a gift card\n" +
			"     Failure/Error: raise \"boom\"\n\n" +
			"Finished in 2 seconds\n2 examples, 2 failures\n\nFailed examples:\n\n" +
			"rspec ./spec/cart_spec.rb:4 # Cart adds a gift card\n" +
			"rspec ./spec/cart_spec.rb:9 # Cart removes a gift card\n" +
			"##[error]Process completed with exit code 1.\n"))
		found := Find(lines, 0, -1)
		if len(found) != 2 {
			t.Fatalf("len = %d, want 2", len(found))
		}
		if found[0].Location != "spec/cart_spec.rb:4" || found[1].Location != "spec/cart_spec.rb:9" {
			t.Fatalf("unexpected locations: %+v", found)
		}
	})

	t.Run("cucumber", func(t *testing.T) {
		lines := github.ParseLog([]byte("Failing Scenarios:\n" +
			"cucumber features/checkout.feature:12 # Scenario: Pay with a gift card\n" +
			"cucumber features/cart.feature:30 # Scenario: Empty the cart\n\n"))
		found := Find(lines, 0, -1)
		if len(found) != 2 || found[0].Location != "features/checkout.feature:12" {
			t.Fatalf("unexpected cucumber failures: %+v", found)
		}
	})

	t.Run("minitest", func(t *testing.T) {
		lines := github.ParseLog([]byte("Failure:\n" +
			"OrderTotalTest#test_includes_tax [test/models/order_total_test.rb:18]:\n" +
			"Expected: 121.0\n  Actual: 100.0\n\n"))
		found := Find(lines, 0, -1)
		if len(found) != 1 || found[0].Location != "test/models/order_total_test.rb:18" || found[0].Detail != "Expected: 121.0" {
			t.Fatalf("unexpected minitest failure: %+v", found)
		}
	})

	t.Run("pytest_jest_go", func(t *testing.T) {
		py := Find(github.ParseLog([]byte("FAILED tests/test_cart.py::test_total - assert 100 == 121\n")), 0, -1)
		if len(py) != 1 || py[0].Location != "tests/test_cart.py" || py[0].Detail != "assert 100 == 121" {
			t.Fatalf("unexpected pytest failure: %+v", py)
		}
		jest := Find(github.ParseLog([]byte("  ● Cart › adds a gift card\n")), 0, -1)
		if len(jest) != 1 || jest[0].Title != "Cart › adds a gift card" {
			t.Fatalf("unexpected jest failure: %+v", jest)
		}
		goFail := Find(github.ParseLog([]byte("--- FAIL: TestCartTotal (0.00s)\n")), 0, -1)
		if len(goFail) != 1 || goFail[0].Title != "TestCartTotal" {
			t.Fatalf("unexpected go failure: %+v", goFail)
		}
	})

	t.Run("annotations_and_exit_code_fallback", func(t *testing.T) {
		ann := Find(github.ParseLog([]byte("##[error]app/models/cart.rb#L12: Style/StringLiterals\n##[error]Process completed with exit code 1.\n")), 0, -1)
		if len(ann) != 1 || ann[0].Location != "app/models/cart.rb:12" {
			t.Fatalf("unexpected annotation failure: %+v", ann)
		}
		fallback := Find(github.ParseLog([]byte("make: *** [all] Error 2\n##[error]Process completed with exit code 2.\n")), 0, -1)
		if len(fallback) != 1 || fallback[0].Line != 1 {
			t.Fatalf("unexpected fallback failure: %+v", fallback)
		}
	})
}
