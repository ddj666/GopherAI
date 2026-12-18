package main

import "testing"

func TestMaintenanceScope(t *testing.T) {
	for _, o := range []options{{}, {check: true, apply: true, user: 1}, {apply: true}, {retry: true}, {check: true, repair: true, user: 1}, {reconcile: true, repair: true}} {
		if o.validate() == nil {
			t.Fatal("unsafe options", o)
		}
	}
	for _, o := range []options{{check: true}, {reconcile: true}, {verify: true}, {apply: true, user: 1}, {retry: true, user: 1}, {reconcile: true, repair: true, user: 1}} {
		if err := o.validate(); err != nil {
			t.Fatal(err)
		}
	}
}
