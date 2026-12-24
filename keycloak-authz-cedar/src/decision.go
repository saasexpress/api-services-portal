package main

import (
	"embed"
	"log"
	"slices"
	"strings"

	"github.com/cedar-policy/cedar-go"
)

// Each file holds one statement. Its basename is the stable Cedar diagnostic ID.
//
//go:embed policies/*.cedar
var policyFiles embed.FS

var rules = func() *cedar.PolicySet {
	files, err := policyFiles.ReadDir("policies")
	if err != nil {
		panic(err)
	}
	set := cedar.NewPolicySet()
	for _, file := range files {
		path := "policies/" + file.Name()
		source, err := policyFiles.ReadFile(path)
		if err != nil {
			panic(err)
		}
		var p cedar.Policy
		if err := p.UnmarshalCedar(source); err != nil {
			panic(path + ": " + err.Error())
		}
		p.SetFilename(path)
		set.Add(cedar.PolicyID(strings.TrimSuffix(file.Name(), ".cedar")), &p)
	}
	return set
}()

func uid(kind cedar.EntityType, id string) cedar.EntityUID {
	return cedar.NewEntityUID(kind, cedar.String(id))
}

func authorize(entities cedar.EntityMap, req cedar.Request) (bool, cedar.Diagnostic) {
	decision, diag := cedar.Authorize(rules, entities, req)
	// Cedar normally skips a rule with an evaluation error. Never let a broken
	// constraint be bypassed by another matching permit.
	for _, err := range diag.Errors {
		log.Printf("Cedar evaluation failed for policy %s", err.PolicyID)
	}
	return decision == cedar.Allow && len(diag.Errors) == 0, diag
}

func (s *server) canManage(who identity) bool {
	serverID := uid("ResourceServer", s.uuid)
	entities := cedar.EntityMap{
		serverID: {UID: serverID, Attributes: cedar.NewRecord(cedar.RecordMap{
			"serviceAccount": uid("User", s.serviceUser), "client": uid("Client", s.client),
		})},
	}
	ok, _ := authorize(entities, cedar.Request{
		Principal: uid("User", who.Sub), Action: uid("Action", "manage"), Resource: serverID,
		Context: cedar.NewRecord(cedar.RecordMap{"client": uid("Client", who.Client)}),
	})
	return ok
}

type permission struct {
	ID     string   `json:"rsid"`
	Name   string   `json:"rsname"`
	Scopes []string `json:"scopes"`
}

func (st *state) evaluate(who identity, groups []string, requests []request) []permission {
	facts := st.facts(who, groups)
	var results []permission
	// Expand UMA selectors only over registered resource/scope pairs. Request
	// filtering controls the response shape, never the authorization outcome.
	for _, v := range st.Resources {
		allowed := permission{ID: v.ID, Name: v.Name}
		for _, sc := range v.Scopes {
			if !slices.ContainsFunc(requests, func(q request) bool {
				return (q.ID == "" || q.ID == v.ID) && (len(q.Scopes) == 0 || slices.Contains(q.Scopes, sc.Name))
			}) {
				continue
			}
			if ok, _ := authorize(facts.entities, facts.request(v.ID, sc)); ok {
				allowed.Scopes = append(allowed.Scopes, sc.Name)
			}
		}
		if len(allowed.Scopes) > 0 {
			results = append(results, allowed)
		}
	}
	return results
}
