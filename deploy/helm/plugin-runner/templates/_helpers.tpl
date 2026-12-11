{{- define "plugin-runner.namespace" -}}
{{- .Values.namespace.name -}}
{{- end -}}

{{- define "plugin-runner.labels" -}}
app.kubernetes.io/name: plugin-runner
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/part-of: aiforge
app.kubernetes.io/component: plugin-isolation
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "plugin-runner.podLabels" -}}
app.kubernetes.io/part-of: aiforge
app.kubernetes.io/component: plugin
aiforge.io/plugin: "true"
{{- end -}}
