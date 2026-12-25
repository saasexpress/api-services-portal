{{- define "portal.secret" -}}
{{- default (printf "%s-credentials" .Release.Name) .Values.credentialsSecret -}}
{{- end -}}

{{- define "portal.keycloakHost" -}}
{{- default (printf "%s-keycloak" .Release.Name) .Values.keycloak.hostname -}}
{{- end -}}

{{- define "portal.issuer" -}}
{{- if .Values.keycloak.enabled -}}
{{- printf "http://%s:%v/auth/realms/%s" (include "portal.keycloakHost" .) .Values.keycloak.port .Values.keycloak.realm -}}
{{- else -}}
{{- required "Set keycloak.issuer for external Keycloak" .Values.keycloak.issuer | trimSuffix "/" -}}
{{- end -}}
{{- end -}}

{{- define "portal.env" -}}
- name: {{ index . 1 }}
  valueFrom:
    secretKeyRef:
      name: {{ include "portal.secret" (index . 0) }}
      key: {{ index . 2 }}
{{- end -}}

{{- define "portal.pod" -}}
automountServiceAccountToken: false
{{- with .Values.hostAliases }}
hostAliases:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.imagePullSecrets }}
imagePullSecrets:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- end -}}

{{- define "portal.frontend" -}}
{{- $name := default "frontend" .Values.frontend.nameOverride -}}
{{- default (ternary .Release.Name (printf "%s-%s" .Release.Name $name) (contains $name .Release.Name)) .Values.frontend.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "portal.waitForDatabase" -}}
{{- if .Values.postgres.enabled }}
initContainers:
  - name: wait-for-postgres
    image: {{ .Values.postgres.image }}
    command: [sh, -ec]
    args:
      - until pg_isready -h {{ .Release.Name }}-postgres -U postgres; do sleep 2; done
{{- end }}
{{- end }}
