{{/*
The config.yaml of config-store: the same keys as the file of that name in the project root.
*/}}
{{- define "receipt-tracker.config" -}}
token_expire_seconds: {{ include "receipt-tracker.wholeNumber" .Values.token_expire_seconds }}
storage_quota_mib: {{ include "receipt-tracker.wholeNumber" .Values.storage_quota_mib }}
receipt_defaults:
  {{- range $name, $value := .Values.receipt_defaults }}
  {{ $name }}: {{ include "receipt-tracker.wholeNumber" $value }}
  {{- end }}
{{- end }}

{{/*
Helm reads numbers as floating point and would write a large one as 4.294967295e+09, which
config-store refuses. Anything that is not a whole number is passed on as it is, so that config-store
refuses it: int64 alone would turn a mistake into 0, and a token lifetime of 0 means forever.
*/}}
{{- define "receipt-tracker.wholeNumber" -}}
{{- if and (kindIs "float64" .) (eq (float64 (int64 .)) .) -}}
{{ int64 . }}
{{- else -}}
{{ . }}
{{- end -}}
{{- end }}

{{/*
What authorization-server and user-manager share. It is not in their ConfigMaps, because the key is a
secret and because a change here restarts the pods.
*/}}
{{- define "receipt-tracker.loginEnv" -}}
- name: SERVICE_KEY
  valueFrom:
    secretKeyRef:
      {{- if .Values.service_key.existingSecretName }}
      name: {{ .Values.service_key.existingSecretName }}
      key: {{ .Values.service_key.existingSecretKey | default "SERVICE_KEY" }}
      {{- else }}
      name: {{ .Release.Name }}-service-key
      key: SERVICE_KEY
      {{- end }}
- name: TRUSTED_PROXIES
  value: {{ include "receipt-tracker.wholeNumber" .Values.trusted_proxies | quote }}
{{- end }}

{{/*
The Service of the Valkey subchart. The name comes from the subchart's own template, so it stays right
when it is overridden.
*/}}
{{- define "receipt-tracker.cache.address" -}}
{{- $name := printf "%s-valkey" .Release.Name -}}
{{- if .Values.valkey.enabled -}}
{{- $name = include "valkey.fullname" .Subcharts.valkey -}}
{{- end -}}
{{ $name }}.{{ .Release.Namespace }}.svc.cluster.local
{{- end }}

{{/*
Object storage: the RustFS subchart if it is enabled, otherwise the external S3 service in
file_vault.object_storage. Names and ports come from the subchart's own templates and values, so they
stay right when those are overridden.
*/}}
{{- define "receipt-tracker.objectStorage.address" -}}
{{- $address := tpl (.Values.file_vault.object_storage.address | default "") . -}}
{{- if .Values.rustfs.enabled -}}
{{- if $address -}}
{{- fail "file_vault.object_storage.address is for an external S3 service: set rustfs.enabled to false to use it, or leave it empty to use RustFS" -}}
{{- end -}}
{{- $rustfs := .Subcharts.rustfs -}}
{{ include "rustfs.fullname" $rustfs }}-svc.{{ .Release.Namespace }}.svc.cluster.local:{{ $rustfs.Values.service.endpoint.port }}
{{- else -}}
{{- if not $address -}}
{{- fail "rustfs.enabled is false, so file_vault.object_storage.address must name an external S3 service" -}}
{{- end -}}
{{- if contains "/" $address -}}
{{- fail "file_vault.object_storage.address must be a host and optional port, without https:// or a path; use file_vault.object_storage.secure to choose HTTPS" -}}
{{- end -}}
{{ $address }}
{{- end -}}
{{- end }}

{{- define "receipt-tracker.objectStorage.secure" -}}
{{- if .Values.rustfs.enabled -}}
false
{{- else -}}
{{ tpl (toString .Values.file_vault.object_storage.secure) . }}
{{- end -}}
{{- end }}

{{- define "receipt-tracker.objectStorage.credentialsEnv" -}}
{{- $credentials := .Values.file_vault.object_storage.credentials -}}
{{- $secret := "file-vault-object-storage" -}}
{{- $accessKey := "MINIO_ACCESS_KEY" -}}
{{- $secretKey := "MINIO_SECRET_KEY" -}}
{{- if .Values.rustfs.enabled -}}
{{- $secret = include "rustfs.secretName" .Subcharts.rustfs -}}
{{- $accessKey = "RUSTFS_ACCESS_KEY" -}}
{{- $secretKey = "RUSTFS_SECRET_KEY" -}}
{{- else if $credentials.existingSecretName -}}
{{- $secret = $credentials.existingSecretName -}}
{{- $accessKey = $credentials.existingSecretAccessKey | default $accessKey -}}
{{- $secretKey = $credentials.existingSecretSecretKey | default $secretKey -}}
{{- end -}}
- name: MINIO_ACCESS_KEY
  valueFrom:
    secretKeyRef:
      name: {{ $secret }}
      key: {{ $accessKey }}
- name: MINIO_SECRET_KEY
  valueFrom:
    secretKeyRef:
      name: {{ $secret }}
      key: {{ $secretKey }}
{{- end }}

{{/*
Changes with the settings and with credentials given as values, but not with the content of a Secret
that already exists.
*/}}
{{- define "receipt-tracker.objectStorage.checksum" -}}
{{- $storage := .Values.file_vault.object_storage -}}
{{- list (include "receipt-tracker.objectStorage.address" .) (include "receipt-tracker.objectStorage.secure" .) $storage .Values.rustfs.secret | toJson | sha256sum -}}
{{- end }}
