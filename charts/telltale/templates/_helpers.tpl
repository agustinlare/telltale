{{- define "telltale.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "telltale.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "telltale.selectorLabels" -}}
app.kubernetes.io/name: {{ include "telltale.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "telltale.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{ include "telltale.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/component: admission-webhook
{{- end }}

{{- define "telltale.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "telltale.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{- define "telltale.image" -}}
{{- if .Values.image.digest }}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest }}
{{- else }}
{{- printf "%s:%s" .Values.image.repository (default .Chart.AppVersion .Values.image.tag) }}
{{- end }}
{{- end }}

{{/* Secret holding the serving certificate. */}}
{{- define "telltale.tlsSecretName" -}}
{{- if eq .Values.tls.mode "manual" }}
{{- .Values.tls.existingSecret }}
{{- else }}
{{- printf "%s-tls" (include "telltale.fullname" .) }}
{{- end }}
{{- end }}

{{/* Secret holding credentials, empty when none is needed. */}}
{{- define "telltale.secretName" -}}
{{- if .Values.secrets.existingSecret }}
{{- .Values.secrets.existingSecret }}
{{- else if or .Values.secrets.webhookUrl .Values.secrets.smtpUser }}
{{- include "telltale.fullname" . }}
{{- end }}
{{- end }}

{{/* Cross-field validation that the JSON schema cannot express. */}}
{{- define "telltale.validate" -}}
{{- $v := .Values }}
{{- if and (eq $v.config.transport "mail") (empty $v.config.smtp.to) }}
{{- fail "config.smtp.to must list at least one recipient when config.transport=mail" }}
{{- end }}
{{- if and (ne $v.config.transport "mail") (not $v.secrets.existingSecret) (not $v.secrets.webhookUrl) }}
{{- fail (printf "config.transport=%s needs secrets.webhookUrl or secrets.existingSecret" $v.config.transport) }}
{{- end }}
{{- if and (eq $v.tls.mode "manual") (or (not $v.tls.existingSecret) (not $v.tls.caBundle)) }}
{{- fail "tls.mode=manual requires tls.existingSecret and tls.caBundle" }}
{{- end }}
{{- if not (or $v.webhook.namespaces.enabled $v.webhook.applications.enabled) }}
{{- fail "enable at least one of webhook.namespaces or webhook.applications" }}
{{- end }}
{{- end }}

{{- define "telltale.webhookCommon" -}}
admissionReviewVersions: ["v1"]
# Notifications are skipped for dry-run requests.
sideEffects: NoneOnDryRun
failurePolicy: {{ .Values.webhook.failurePolicy }}
matchPolicy: Equivalent
timeoutSeconds: {{ .Values.webhook.timeoutSeconds }}
clientConfig:
  service:
    name: {{ include "telltale.fullname" . }}
    namespace: {{ .Release.Namespace }}
    path: /validate
    port: {{ .Values.service.port }}
  {{- if eq .Values.tls.mode "manual" }}
  caBundle: {{ .Values.tls.caBundle }}
  {{- end }}
{{- end }}
