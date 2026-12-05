{{/* Shared template helpers for the PLM chart. */}}

{{- define "plm.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "plm.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "plm.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* Usage: include "plm.labels" $ */}}
{{- define "plm.labels" -}}
helm.sh/chart: {{ include "plm.chart" . }}
app.kubernetes.io/name: {{ include "plm.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/part-of: plm
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{/* Usage: include "plm.selectorLabels" (dict "root" $ "component" "api") */}}
{{- define "plm.selectorLabels" -}}
app.kubernetes.io/name: {{ include "plm.name" .root }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{/* Usage: include "plm.componentLabels" (dict "root" $ "component" "api") */}}
{{- define "plm.componentLabels" -}}
{{ include "plm.labels" .root }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{/* Usage: include "plm.image" (dict "registry" .Values.image.registry "image" .Values.api.image "appVersion" .Chart.AppVersion) */}}
{{- define "plm.image" -}}
{{- $img := .image -}}
{{- if $img.digest -}}
{{- printf "%s/%s@%s" .registry $img.repository $img.digest -}}
{{- else -}}
{{- $tag := default .appVersion $img.tag -}}
{{- if eq $tag "latest" -}}
{{- fail "image tag 'latest' is not allowed: set a version tag or image digest" -}}
{{- end -}}
{{- printf "%s/%s:%s" .registry $img.repository $tag -}}
{{- end -}}
{{- end -}}

{{- define "plm.serviceAccountName" -}}
{{- default (include "plm.fullname" .) .Values.serviceAccount.name -}}
{{- end -}}

{{/* In-cluster API URL used by the web frontend. */}}
{{- define "plm.apiUrl" -}}
{{- if .Values.web.apiUrl -}}
{{- .Values.web.apiUrl -}}
{{- else -}}
{{- printf "http://%s-api.%s.svc:%d" (include "plm.fullname" .) .Release.Namespace (int .Values.api.port) -}}
{{- end -}}
{{- end -}}

{{- define "plm.talaanCAEnabled" -}}
{{- if .Values.talaan.caConfigMap -}}true{{- end -}}
{{- end -}}

{{/* Pod-level hardening shared by all PLM pods (PSS restricted). */}}
{{- define "plm.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{- define "plm.containerSecurityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
privileged: false
capabilities:
  drop:
    - ALL
{{- end -}}

{{/* Secret-backed env for api/worker. Usage: include "plm.secretEnv" $ */}}
{{- define "plm.secretEnv" -}}
- name: PLM_DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ .Values.secrets.api.existingSecret | quote }}
      key: {{ .Values.secrets.api.keys.databaseUrl | quote }}
- name: PLM_OUTBOX_SIGNING_SECRET
  valueFrom:
    secretKeyRef:
      name: {{ .Values.secrets.api.existingSecret | quote }}
      key: {{ .Values.secrets.api.keys.outboxSigningSecret | quote }}
{{- if eq .Values.talaan.mode "http" }}
- name: PLM_TALAAN_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ .Values.secrets.api.existingSecret | quote }}
      key: {{ .Values.secrets.api.keys.talaanPassword | quote }}
{{- end }}
{{- if .Values.secrets.api.keys.secretsKey }}
- name: PLM_SECRETS_KEY
  valueFrom:
    secretKeyRef:
      name: {{ .Values.secrets.api.existingSecret | quote }}
      key: {{ .Values.secrets.api.keys.secretsKey | quote }}
{{- end }}
{{- if .Values.secrets.api.keys.secretsKeyPrevious }}
- name: PLM_SECRETS_KEY_PREVIOUS
  valueFrom:
    secretKeyRef:
      name: {{ .Values.secrets.api.existingSecret | quote }}
      key: {{ .Values.secrets.api.keys.secretsKeyPrevious | quote }}
{{- end }}
{{- end -}}

{{/* CA volumes + mounts: Talaan (talaan.caConfigMap), the OTLP collector (otel.caConfigMap) and the OIDC issuer
(oidc.caConfigMap), each only when set. */}}
{{- define "plm.caVolumeMount" -}}
{{- if include "plm.talaanCAEnabled" . }}
- name: talaan-ca
  mountPath: /etc/plm/talaan
  readOnly: true
{{- end }}
{{- if .Values.otel.caConfigMap }}
- name: otel-ca
  mountPath: /etc/plm/otel
  readOnly: true
{{- end }}
{{- include "plm.oidcCAVolumeMount" . }}
{{- end -}}

{{- define "plm.oidcCAVolumeMount" -}}
{{- if .Values.oidc.caConfigMap }}
- name: oidc-ca
  mountPath: /etc/plm/oidc
  readOnly: true
{{- end }}
{{- end -}}

{{- define "plm.oidcCAVolume" -}}
{{- with .Values.oidc.caConfigMap }}
- name: oidc-ca
  configMap:
    name: {{ . | quote }}
    items:
      - key: ca.crt
        path: ca.crt
{{- end }}
{{- end -}}

{{- define "plm.caVolume" -}}
{{- if include "plm.talaanCAEnabled" . }}
- name: talaan-ca
  configMap:
    name: {{ .Values.talaan.caConfigMap | quote }}
    items:
      - key: ca.crt
        path: ca.crt
{{- end }}
{{- with .Values.otel.caConfigMap }}
- name: otel-ca
  configMap:
    name: {{ . | quote }}
    items:
      - key: ca.crt
        path: ca.crt
{{- end }}
{{- include "plm.oidcCAVolume" . }}
{{- end -}}

{{/* Scheduling fields for a component. Usage: include "plm.scheduling" .Values.api */}}
{{- define "plm.scheduling" -}}
{{- with .nodeSelector }}
nodeSelector:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .tolerations }}
tolerations:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .affinity }}
affinity:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .topologySpreadConstraints }}
topologySpreadConstraints:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- end -}}

{{/* nginx config for the web LAN TLS sidecar. Usage: include "plm.webLanNginx" $ */}}
{{- define "plm.webLanNginx" -}}
{{- $rl := .Values.web.lan.rateLimit }}
worker_processes 1;
pid /tmp/nginx.pid;
error_log /dev/stderr warn;
events { worker_connections 512; }
http {
  access_log off;
  server_tokens off;
  client_body_temp_path /tmp/client_body;
  proxy_temp_path /tmp/proxy;
  fastcgi_temp_path /tmp/fastcgi;
  uwsgi_temp_path /tmp/uwsgi;
  scgi_temp_path /tmp/scgi;
  client_max_body_size 10m;
  # Auth.js session cookies are chunked and large.
  large_client_header_buffers 8 32k;
  # SEC-15: over the limit answers 429 (not the default 503).
  limit_req_status 429;
  limit_req_zone $binary_remote_addr zone=plm_signin:10m rate={{ $rl.signinRate }};
  # Only POST is counted: the key is empty for other methods, and nginx does not limit empty keys.
  map $request_method $plm_write_key {
    POST $binary_remote_addr;
    default "";
  }
  limit_req_zone $plm_write_key zone=plm_write:10m rate={{ $rl.writeRate }};
  server {
    listen 8443 ssl;
    ssl_certificate /etc/plm/tls/tls.crt;
    ssl_certificate_key /etc/plm/tls/tls.key;
    ssl_protocols TLSv1.2 TLSv1.3;
    add_header Strict-Transport-Security "max-age=31536000" always;
    # Sign-in pages (page and Auth.js routes; /api/auth/session is polled and is not limited).
    location ~ ^/(signin|api/auth/signin|api/auth/callback)(/|$) {
      limit_req zone=plm_signin burst={{ $rl.signinBurst }} nodelay;
      limit_req zone=plm_write burst={{ $rl.writeBurst }} nodelay;
      {{- include "plm.webLanProxy" . | nindent 6 }}
    }
    location / {
      limit_req zone=plm_write burst={{ $rl.writeBurst }} nodelay;
      {{- include "plm.webLanProxy" . | nindent 6 }}
    }
  }
}
{{- end -}}

{{- define "plm.webLanProxy" -}}
proxy_pass http://127.0.0.1:{{ .Values.web.port }};
proxy_http_version 1.1;
proxy_set_header Host $host;
proxy_set_header X-Forwarded-Proto https;
proxy_set_header X-Forwarded-Host $host;
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
proxy_buffer_size 32k;
proxy_buffers 8 32k;
{{- end -}}
