{{- define "chain-indexer.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "chain-indexer.fullname" -}}
{{- printf "%s-%s" .Release.Name (include "chain-indexer.name" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "chain-indexer.labels" -}}
app.kubernetes.io/name: {{ include "chain-indexer.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}
