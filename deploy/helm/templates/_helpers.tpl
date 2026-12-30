{{/*
The config.yaml of config-store: the same keys as the file of that name in the project root.
*/}}
{{- define "receipt-tracker.config" -}}
token_expire_seconds: {{ include "receipt-tracker.wholeNumber" .Values.token_expire_seconds }}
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
