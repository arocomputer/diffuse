package config

import (
	"context"
	"testing"
	"time"
)

func TestPlanRotationIsExclusiveAndPersistsBeforeUnlock(t *testing.T) {
	t.Setenv("DIFFUSE_HOME", t.TempDir()+"/private")
	var host string
	err := UpdatePlan(t.Context(), func(p *Plan) error {
		host = p.Host
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if err := UpdatePlan(ctx, func(*Plan) error { t.Fatal("second process acquired active grant"); return nil }); err == nil || ctx.Err() == nil {
			t.Fatal("account lock did not respect deadline")
		}
		p.Client, p.Subject = "fixture", "subject"
		p.Access, p.Refresh = "access", "renew"
		p.Expires = time.Now().Add(time.Hour).UnixMilli()
		p.Scopes = []string{"chatgpt.tokens.use.direct"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := UpdatePlan(t.Context(), func(p *Plan) error {
		if p.Host != host || p.Refresh != "renew" {
			t.Fatal("next caller missed the rotated session")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestNewLoginCanFinishWhileAnOlderBrowserIsWaiting(t *testing.T) {
	t.Setenv("DIFFUSE_HOME", t.TempDir()+"/private")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	err := AuthorizePlan(ctx, func(older *Plan) error {
		older.Client, older.Subject = "old", "subject"
		if err := AuthorizePlan(ctx, func(newer *Plan) error {
			if newer.Host != older.Host {
				t.Fatal("concurrent login changed the installation ID")
			}
			newer.Client, newer.Subject = "new", "subject"
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return nil
	})
	if err == nil {
		t.Fatal("stale login succeeded")
	}
	if err := UpdatePlan(ctx, func(p *Plan) error {
		if p.Client != "new" {
			t.Fatal("stale login overwrote the newer registration")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
