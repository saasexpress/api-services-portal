package controllers

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"os"
	"strings"
)

//go:embed methods.json
var methods json.RawMessage

func about(w http.ResponseWriter, r *http.Request) {
	public := func(names map[string]string) map[string]any {
		out := map[string]any{}
		for key, name := range names {
			if val, ok := os.LookupEnv("NEXT_PUBLIC_" + name); ok {
				out[key] = val
			}
		}
		return out
	}
	info := public(map[string]string{"version": "APP_VERSION", "revision": "APP_REVISION", "cluster": "KUBE_CLUSTER", "apiRootUrl": "API_ROOT"})
	info["identities"] = map[string][]string{"developer": strings.Split(os.Getenv("NEXT_PUBLIC_DEVELOPER_IDS"), ","), "provider": strings.Split(os.Getenv("NEXT_PUBLIC_PROVIDER_IDS"), ",")}
	info["identityContent"] = methods
	info["accountLinks"] = public(map[string]string{"bceidUrl": "ACCOUNT_BCEID_URL", "bcscUrl": "ACCOUNT_BCSC_URL"})
	info["helpLinks"] = public(map[string]string{"helpDeskUrl": "HELP_DESK_URL", "helpTeamsAlertsUrl": "HELP_TEAMS_ALERTS_URL", "helpTeamsOperationsUrl": "HELP_TEAMS_OPERATIONS_URL", "helpTeamsAccessRequestUrl": "HELP_TEAMS_ACCESS_REQUEST_URL", "helpIssueUrl": "HELP_ISSUE_URL", "helpApiDocsUrl": "HELP_API_DOCS_URL", "helpSupportUrl": "HELP_SUPPORT_URL", "helpReleaseUrl": "HELP_RELEASE_URL", "helpStatusUrl": "HELP_STATUS_URL", "helpAddOrgUrl": "HELP_ADD_ORG_URL", "helpChangeOrgUrl": "CHANGE_ORG_URL"})
	write(w, 200, info)
}
