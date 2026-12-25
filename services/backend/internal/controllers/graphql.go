package controllers

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

func LoadQueries(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	docs := map[string]string{}
	byID := map[string]string{}
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".gql" {
			continue
		}
		text, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(e.Name(), ".gql")
		id := name[strings.LastIndex(name, "-")+1:]
		if previous, found := byID[id]; found && previous != string(text) {
			return nil, fmt.Errorf("conflicting GraphQL documents for %s", id)
		}
		byID[id] = string(text)
		docs[string(text)] = id
	}
	return docs, nil
}

var legacyOperation = map[string]string{
	"b3627d": "b9f31a", "5742c2": "b9f31a", "ca2753": "386f4b", "858cc0": "498abc", "270ce3": "6cad1c", "a28296": "835d9a",
}
var applicationOperations = map[string]string{
	"312522": "createApplication",
	"8b0644": "updateApplication",
	"7fc130": "deleteApplication",
	"f0c654": "form",
}

var teamOperations = map[string]string{
	"710ac3": "createUmaPolicy", "d78565": "createUmaPolicy", "7e4a9a": "updateUmaPolicy", "33a029": "updateUmaPolicy", "eeebd7": "updateUmaPolicy", "990f9d": "deleteUmaPolicy",
	"1fc5e5": "updatePermissions", "f7b2ea": "grantPermissions", "215818": "revokePermissions",
	"9b5070": "permissionsWithResource", "947d84": "permissionsWithOrg", "cb7391": "permissionsWithScopes",
	"cc221e": "getUmaPoliciesForResource",
	"95d8d5": "getOrgPoliciesForResource",
	"62d8d7": "getResourceSet",
	"411eb0": "getPermissionTicketsForResource",
	"a27509": "grantPermissions",
	"ca2482": "updatePermissions",
	"a53363": "updatePermissions",
	"9befd7": "revokePermissions",
	"ccede3": "revokePermissions",
	"a0fe3f": "revokePermissions",
}

var operationHeader = regexp.MustCompile(`^\s*(?:query|mutation)\s+([_A-Za-z][_A-Za-z0-9]*)\b`)

type graphqlWriter struct{ http.ResponseWriter }

func (s Server) graphql(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType != "application/json" || err != nil || r.URL.RawQuery != "" {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		r.Body.Close()
		if err != nil {
			http.Error(w, "invalid body", 400)
			return
		}

		var request struct {
			Query, OperationName string
			Variables            map[string]json.RawMessage
		}
		if json.Unmarshal(body, &request) != nil {
			http.Error(w, "invalid GraphQL request", 400)
			return
		}
		id, ok := s.Queries[request.Query]
		if !ok {
			write(w, 403, map[string]string{"error": "invalid_query"})
			return
		}
		if request.OperationName != "" {
			header := operationHeader.FindStringSubmatch(request.Query)
			if len(header) != 2 || header[1] != request.OperationName {
				write(w, 400, map[string]string{"error": "invalid_operation"})
				return
			}
		}
		// These historical allowlist documents differ only in operation name,
		// nullability of an input checked by the handler, or a smaller field set.
		if canonical, ok := legacyOperation[id]; ok {
			id = canonical
		}
		w = graphqlWriter{w}
		w.Header().Set("Cache-Control", "no-store")
		switch id {
		case "ea167e", "eab65c":
			// Invalid documents exist in the historical allowlist. Never
			// infer missing selections or repair a mutation on the caller's behalf.
			message, code := `Syntax Error: Expected Name, found "}".`, "GRAPHQL_PARSE_FAILED"
			if id == "eab65c" {
				message, code = `Variable "$prodId" is not defined by operation "RevokeAccessFromConsumer".`, "GRAPHQL_VALIDATION_FAILED"
			}
			write(w, 200, map[string]any{"errors": []any{map[string]any{"message": message, "extensions": map[string]string{"code": code}}}})
			return
		case "3f49e7", "b680e8", "7073cc", "e5f972", "e373a8", "8d4dec":
			s.consumerLegacy(w, r, id, request.Variables)
			return
		case "64bc12", "f5a769", "4dbd7b", "cb3a6c", "3a56c3", "1f3608", "d90843", "f1a699", "1cfabf", "2fd4f6", "93b84d", "ead187", "600990", "ffe211", "adb2e7", "6109bf", "02a1cb", "b2c257", "f201b4", "11eb04", "19e539", "ff7109", "647e6a", "b458fc", "e416ed", "26f198", "fabe95", "418bde", "4f8965", "e22f2c", "6e5241", "5d889f", "c6990f", "c80a0c", "d3af35", "e4615f", "e5e2fa", "a46069", "6fc494", "b1f8bc", "680ee1", "7fb1c5", "e3eb85", "ed7ebd":
			s.historical(w, r, id, request.Query, request.Variables)
			return
		}
		if id == "1e1a46" || id == "21b871" {
			s.labels(w, r, id, request.Variables)
			return
		}
		if id == "b33498" || id == "59b528" || id == "6cad1c" {
			s.consumerActions(w, r, id, request.Variables)
			return
		}
		if issuerOps[id] != "" {
			s.issuer(w, r, id, request.Variables)
			return
		}
		if id == "1f4e73" || id == "b7df46" || id == "4f77cd" || id == "6fb067" || id == "5deac5" || id == "386f4b" || id == "17d5dc" {
			s.consumer(w, r, id, request.Variables)
			return
		}
		if id == "c9e3c7" {
			if request.Variables == nil {
				validation(w, "variables", "Missing approval")
				return
			}
			request.Variables["labels"] = json.RawMessage(`"[]"`)
			id = "427398"
		}
		if id == "427398" || id == "498abc" || id == "d0c67b" {
			s.review(w, r, id, request.Variables)
			return
		}
		if id == "86e872" || id == "a4320a" {
			s.collect(w, r, request.Variables)
			return
		}
		if id == "92a948" || id == "0c2f56" || id == "0c6fa7" || id == "02ce40" {
			s.accessView(w, r, id, request.Variables)
			return
		}
		if id == "e1b6fe" {
			s.submit(w, r, request.Variables)
			return
		}
		if op := applicationOperations[id]; op != "" {
			s.application(w, r, op, request.Variables)
			return
		}
		if id == "afc05a" || id == "51c470" || id == "b2df18" {
			s.namespaces(w, r, id)
			return
		}
		if op := teamOperations[id]; op != "" {
			s.team(w, r, op, request.Variables)
			return
		}
		switch id {
		case "0dc9ad", "5918f7", "85071c", "d7f179", "c826ea", "a5ae8c", "42a853", "093a62":
			s.changeGateway(w, r, id, request.Variables)
			return
		case "ab160b", "fda0c9", "efc736", "25d785", "413411":
			s.activities(w, r, request.Variables)
			return
		case "c3bf09", "72b5db", "e81b92", "da4627":
			s.personalCredential(w, r, id, request.Variables)
			return
		case "32ae3f", "4a7c34":
			s.accessView(w, r, "92a948", request.Variables)
			return
		case "e02805":
			s.serviceFilters(w, r, request.Variables)
			return
		case "232878", "418f05", "447aac", "6bbb90", "58458d", "423efa", "f190c0", "009886", "50721a", "7f474b", "91cd73":
			s.services(w, r, id, request.Variables)
			return
		case "c9e0e6":
			s.environment(w, r, "b40df8", request.Variables)
			return
		case "d43e71":
			s.environment(w, r, "23a92e", request.Variables)
			return
		case "54b531", "55bb3d", "51da16", "8cdc18", "ad3862", "ae9430", "e89d3a":
			s.removeCatalog(w, r, id, request.Variables)
			return
		case "5561d1", "40235f", "021c11", "8214eb", "b40df8", "9db2f5", "db328d", "23a92e", "014de0":
			s.environment(w, r, id, request.Variables)
			return
		case "b9f31a", "5e0b44", "95add9":
			s.managed(w, r, id, request.Variables)
			return
		case "627fb1", "f43758", "61a4f5":
			u, valid := s.user(r)
			if !valid || u.Namespace == nil || !(slices.Contains(u.Roles, "api-owner") || slices.Contains(u.Roles, "provider-user")) {
				gatewayError(w, business.Forbidden)
				return
			}
			if id == "61a4f5" {
				var resource string
				var scopes []string
				if json.Unmarshal(request.Variables["resourceId"], &resource) != nil || json.Unmarshal(request.Variables["scopes"], &scopes) != nil {
					validation(w, "variables", "Invalid account parameters")
					return
				}
				account, err := s.Gateways.CreateAccount(r.Context(), u, r.Header.Get("X-Forwarded-Access-Token"), resource, os.Getenv("GWA_PROD_ENV_SLUG"), scopes)
				if err != nil {
					gatewayError(w, err)
					return
				}
				w.Header().Set("Cache-Control", "no-store")
				write(w, 200, map[string]any{"data": map[string]any{"createServiceAccount": account}})
				return
			}
			accounts, err := s.Directory.Accounts(r.Context(), *u.Namespace, id == "627fb1")
			if err != nil {
				failed(w)
				return
			}
			write(w, 200, map[string]any{"data": map[string]any{"allNamespaceServiceAccounts": accounts, "allTemporaryIdentities": []map[string]string{{"id": u.ID, "userId": u.UserID}}}})
			return
		case "b739d9", "9d5e16", "5f8043", "339568", "d81cec", "922bd9":
			u, valid := s.user(r)
			var result map[string]any
			if valid && u.Namespace != nil {
				result, err = s.Gateways.Current(r.Context(), r.Header.Get("X-Forwarded-Access-Token"), *u.Namespace, os.Getenv("GWA_PROD_ENV_SLUG"), id == "922bd9")
				if err != nil {
					gatewayError(w, err)
					return
				}
			}
			write(w, 200, map[string]any{"data": map[string]any{"currentNamespace": result}})
			return
		case "62194b", "70d2f3", "a7b31f", "b3ac61":
			u, valid := s.user(r)
			if !valid {
				write(w, 403, map[string]string{"error": "access_denied"})
				return
			}
			apps, err := s.Directory.Applications(r.Context(), u.UserID, id == "70d2f3" || id == "a7b31f")
			if err != nil {
				failed(w)
				return
			}
			result := map[string]any{"myApplications": apps}
			if id != "62194b" {
				result["allTemporaryIdentities"] = []map[string]string{{"id": u.ID, "userId": u.UserID}}
			}
			write(w, 200, map[string]any{"data": result})
			return
		}
		q, ok := business.Resolve(id, request.OperationName, request.Variables)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		u, valid := s.user(r)
		var session business.Session
		session.User.Roles = u.Roles
		if !valid || !q.Allowed(session) {
			write(w, 403, map[string]string{"error": "access_denied"})
			return
		}
		items, err := s.Directory.Lookup(r.Context(), q.ID, q.Value, q.Limit)
		if err != nil {
			failed(w)
			return
		}
		write(w, 200, map[string]any{"data": map[string]any{q.Root: items}})
	})
}
