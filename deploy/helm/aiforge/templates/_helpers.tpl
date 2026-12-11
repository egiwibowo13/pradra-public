{{- define "aiforge.name" -}}
{{- .Chart.Name -}}
{{- end -}}

{{- define "aiforge.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "aiforge.labels" -}}
app.kubernetes.io/name: {{ include "aiforge.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/part-of: aiforge
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "aiforge.selectorLabels" -}}
app.kubernetes.io/name: {{ include "aiforge.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
