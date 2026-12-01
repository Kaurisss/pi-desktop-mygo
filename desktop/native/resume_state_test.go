package main

import (
	"context"
	"testing"
)

func TestResumePointsToSidebar(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	r.d.client = auditRequester(func(context.Context, string, any, any) error {
		panic("/resume should not make a bridge request")
	})
	for _, text := range []string{"/resume", "/resume audit"} {
		r.d.slash(text, v)
		if r.d.current() != v || v.Error != "请从侧边栏打开历史会话" {
			t.Fatalf("%q did not point to the sidebar: %q", text, v.Error)
		}
	}
}
