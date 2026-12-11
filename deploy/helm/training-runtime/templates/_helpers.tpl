{{- define "training-runtime.name" -}}
{{- .Chart.Name -}}
{{- end -}}

{{- define "training-runtime.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "training-runtime.labels" -}}
app.kubernetes.io/name: {{ include "training-runtime.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/part-of: aiforge
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "training-runtime.selectorLabels" -}}
app.kubernetes.io/name: {{ include "training-runtime.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
