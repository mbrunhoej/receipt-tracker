{{/*
The config.yaml of config-store: the same keys as the file of that name in the project root.
*/}}
{{- define "receipt-tracker.config" -}}
token_expire_seconds: {{ include "receipt-tracker.wholeNumber" .Values.token_expire_seconds }}
storage_quota_mib: {{ include "receipt-tracker.wholeNumber" .Values.storage_quota_mib }}
max_accounts: {{ include "receipt-tracker.wholeNumber" .Values.max_accounts }}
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
The name for a Secret of this chart. Stops if a setting names a Secret of the user's own that is called
the same, because this chart would replace it. Takes the root and the name, and the setting that the
name comes from, if there is one.
*/}}
{{- define "receipt-tracker.secretName" -}}
{{- $name := index . 1 -}}
{{- $source := index (append . "") 2 -}}
{{- $values := (index . 0).Values -}}
{{- with $values -}}
{{- $own := dict "service_key.existingSecretName" .service_key.existingSecretName "postgresql.auth.existingSecretName" .postgresql.auth.existingSecretName -}}
{{- if not .authorization_server.hashingKey.generate -}}
{{- $_ := set $own "authorization_server.hashingKey.existingSecretName" .authorization_server.hashingKey.existingSecretName -}}
{{- end -}}
{{- if .rustfs.enabled -}}
{{- $_ := set $own "rustfs.secret.existingSecret" .rustfs.secret.existingSecret -}}
{{- else -}}
{{- $_ := set $own "file_vault.object_storage.credentials.existingSecretName" .file_vault.object_storage.credentials.existingSecretName -}}
{{- end -}}
{{- range $key := list "config_store" "file_vault" "receipt_manager" "user_manager" -}}
{{- $_ := set $own (printf "%s.database.credentials.existingSecretName" $key) (index $values $key).database.credentials.existingSecretName -}}
{{- end -}}
{{- range $setting, $value := $own -}}
{{- if and (eq (toString $value) $name) (ne $setting $source) -}}
{{- fail (printf "%s is %s, but this chart makes a Secret with that name: give yours another name" $setting $name) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{ $name }}
{{- end }}

{{/*
The generated SERVICE_KEY: the one this release already has, or else a random one. It is kept on upgrades,
because a pod that is not restarted would still have the old one, and put into the values, so that both
Secrets get the same. Chart 0.10.0 and older had it in the Secret <release>-service-key.
*/}}
{{- define "receipt-tracker.serviceKey" -}}
{{- if not .Values.service_key.generated -}}
{{- $key := "" -}}
{{- range $name := list "authorization-server" "user-manager" (printf "%s-service-key" .Release.Name) -}}
{{- $key = $key | default (((lookup "v1" "Secret" $.Release.Namespace $name).data | default dict).SERVICE_KEY | default "" | b64dec) -}}
{{- end -}}
{{- $_ := set .Values.service_key "generated" ($key | default (randAlphaNum 48)) -}}
{{- end -}}
{{ .Values.service_key.generated }}
{{- end }}

{{/*
What authorization-server and user-manager share. It is not in their ConfigMaps, because the key is a
secret and because a change here restarts the pods. Takes the root and the name of the application.
*/}}
{{- define "receipt-tracker.loginEnv" -}}
{{- $name := index . 1 -}}
{{- with index . 0 -}}
- name: SERVICE_KEY
  valueFrom:
    secretKeyRef:
      {{- if .Values.service_key.existingSecretName }}
      name: {{ .Values.service_key.existingSecretName }}
      key: {{ .Values.service_key.existingSecretKey | default "SERVICE_KEY" }}
      {{- else }}
      name: {{ $name }}
      key: SERVICE_KEY
      {{- end }}
- name: TRUSTED_PROXIES
  value: {{ include "receipt-tracker.wholeNumber" .Values.trusted_proxies | quote }}
{{- end }}
{{- end }}

{{/*
The password of Postgres. If none is set it is the one this release already has, or else a random one.
That is put into the values, so that every Secret of one rendering gets the same.
*/}}
{{- define "receipt-tracker.postgresql.password" -}}
{{- $auth := .Values.postgresql.auth -}}
{{- if not $auth.password -}}
{{- if not .Values.postgresql.enabled -}}
{{- fail "postgresql.enabled is false, so postgresql.auth.password or postgresql.auth.existingSecretName must give the password of your own server, or every service with a database needs database.credentials.existingSecretName" -}}
{{- end -}}
{{- $name := printf "%s-postgresql" .Release.Name -}}
{{- $password := ((lookup "v1" "Secret" .Release.Namespace $name).data | default dict).POSTGRES_PASSWORD | default "" | b64dec -}}
{{- if not $password -}}
{{- $volume := printf "postgres-data-%s-0" $name -}}
{{- if and .Values.postgresql.persistence.enabled (lookup "v1" "PersistentVolumeClaim" .Release.Namespace $volume) -}}
{{- fail (printf "the volume %s has the data of an earlier installation, but the Secret %s with its password is gone: set postgresql.auth.password to the password it had (postgres, if you never set one), or delete the volume to start empty" $volume $name) -}}
{{- end -}}
{{- $password = randAlphaNum 40 -}}
{{- end -}}
{{- $_ := set $auth "password" $password -}}
{{- end -}}
{{ $auth.password }}
{{- end }}

{{/*
The login of Postgres from postgresql.auth.existingSecretName, as environment variables. Takes the root
and the names of the two variables.
*/}}
{{- define "receipt-tracker.postgresql.loginEnv" -}}
{{- $auth := (index . 0).Values.postgresql.auth -}}
{{- if $auth.password -}}
{{- fail "set postgresql.auth.password or postgresql.auth.existingSecretName, not both" -}}
{{- end -}}
- name: {{ index . 1 }}
  value: {{ required "postgresql.auth needs a username" $auth.username | toString | quote }}
- name: {{ index . 2 }}
  valueFrom:
    secretKeyRef:
      name: {{ $auth.existingSecretName }}
      key: {{ required "postgresql.auth.existingSecretName is set, so postgresql.auth.existingSecretPasswordKey must name the key of the password in that Secret" $auth.existingSecretPasswordKey }}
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
{{- $secret := "file-vault" -}}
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
