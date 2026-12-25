{{- define "portal.kongEnv" -}}
- {name: KONG_DATABASE, value: postgres}
- {name: KONG_PG_HOST, value: "{{ .Release.Name }}-postgres"}
- {name: KONG_PG_DATABASE, value: kong}
- {name: KONG_PG_USER, value: konguser}
- {name: KONG_NGINX_WORKER_PROCESSES, value: "1"}
- {name: KONG_ADMIN_LISTEN, value: "127.0.0.1:8001"}
{{ include "portal.env" (list . "KONG_PG_PASSWORD" "kong-password") }}
{{- end }}

{{- define "portal.sandbox" -}}
{{- if or (not .Values.keycloak.enabled) (not .Values.postgres.enabled) (ne (int .Values.backend.replicas) 1) }}
{{- fail "The kind sandbox needs the bundled database, Keycloak and a single Portal replica" }}
{{- end }}
- name: kong
  image: {{ .Values.sandbox.kongImage }}
  env:
    {{- include "portal.kongEnv" . | nindent 4 }}
  readinessProbe:
    exec:
      command: [kong, health]
    timeoutSeconds: 5
- name: gateway-api
  image: {{ .Values.sandbox.gatewayImage }}
  command: [sh, -ec]
  args:
    - |
      echo "kong-addr: http://127.0.0.1:8001" > /tmp/deck.yaml
      exec python3 wsgi.py
  env:
    - {name: CONFIG_PATH, value: /gateway/production.json}
    - {name: DATA_PLANES_CONFIG_PATH, value: /gateway/data_planes_config.json}
    - {name: ENVIRONMENT, value: production}
    - {name: LOCAL_ENVIRONMENT, value: "True"}
    - {name: HOME, value: /tmp}
  volumeMounts:
    - {name: gateway-config, mountPath: /gateway, readOnly: true}
  readinessProbe:
    tcpSocket: {port: 2000}
    periodSeconds: 5
- name: feeder
  image: {{ .Values.sandbox.feederImage }}
  env:
    - {name: WORKING_PATH, value: /tmp}
    - {name: FEEDER_HOST, value: "127.0.0.1"}
    - {name: DESTINATION_URL, value: "http://127.0.0.1:3000"}
    - {name: KONG_ADMIN_URL, value: "http://127.0.0.1:8001"}
    - {name: CKAN_URL, value: "https://catalog.data.gov.bc.ca"}
  readinessProbe:
    exec:
      command: [curl, -fsS, "http://127.0.0.1:6000/health"]
    timeoutSeconds: 3
{{- end }}
