package main

import (
	"context"
	"strings"
	"testing"
)

func TestRestorePlan(t *testing.T) {
	toc := `1; 2615 2200 SCHEMA - public postgres
2; 0 0 COMMENT - SCHEMA public postgres
3; 1259 1001 TABLE public User postgres
4; 1259 1002 TABLE public Application postgres
5; 1259 1003 TABLE public Environment postgres
6; 1259 1004 TABLE public Organization postgres
7; 1259 1005 TABLE public Product postgres
8; 1259 1006 TABLE public AccessRequest postgres
9; 1259 1007 TABLE public ServiceAccess postgres
10; 0 1001 TABLE DATA public User postgres
11; 0 0 SEQUENCE SET public User_id_seq postgres
12; 2606 1008 FK CONSTRAINT public Application owner_fk postgres
`
	plan, n, err := restorePlan([]byte(toc))
	if err != nil || n != 7 || string(plan) != toc[strings.Index(toc, "3; 1259"):]+"\n" {
		t.Fatalf("unexpected restore plan %d %v\n%s", n, err, plan)
	}
	for _, bad := range []string{"", strings.Replace(toc, "TABLE public User", "TABLE private User", 1), strings.Replace(toc, "TABLE public AccessRequest", "TABLE DATA public AccessRequest", 1)} {
		if _, _, err := restorePlan([]byte(bad)); err == nil {
			t.Error("accepted incomplete source")
		}
	}
}

func TestMissingURLs(t *testing.T) {
	t.Setenv("SOURCE_DATABASE_URL", "")
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background(), true); err == nil {
		t.Fatal("missing configuration")
	}
}
