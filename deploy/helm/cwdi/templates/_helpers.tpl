{{- define "app.name" -}}
{{- .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "app.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "app.selectorLabels" -}}
app.kubernetes.io/name: {{ include "app.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "app.labels" -}}
{{ include "app.selectorLabels" . }}
app.kubernetes.io/version: {{ .Values.image.tag | default .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{- end -}}

{{/*
app.durationSeconds: a Go duration ("10s", "1m30s", "500ms", or 0) in whole
seconds, rounded up. Called with (list "<values key>" <value>) so errors
name the key. Fractions ("1.5s") and µs/ns aren't supported.
*/}}
{{- define "app.durationSeconds" -}}
{{- $key := index . 0 -}}
{{- $v := toString (index . 1) -}}
{{- if eq $v "0" -}}
0
{{- else -}}
{{- if not (regexMatch "^([0-9]+(ms|h|m|s))+$" $v) -}}
{{- fail (printf "%s: %q is not a supported duration; use whole numbers with ms, s, m or h, e.g. 10s or 1m30s" $key $v) -}}
{{- end -}}
{{- $units := dict "ms" 1 "s" 1000 "m" 60000 "h" 3600000 -}}
{{- $ms := int64 0 -}}
{{- range regexFindAll "[0-9]+(ms|h|m|s)" $v -1 -}}
{{- $ms = add $ms (mul (regexFind "^[0-9]+" . | int64) (index $units (regexReplaceAll "^[0-9]+" . ""))) -}}
{{- end -}}
{{- div (add $ms 999) 1000 -}}
{{- end -}}
{{- end -}}

{{/*
app.graceSeconds: terminationGracePeriodSeconds. Derived as drain +
shutdown + 5s so Kubernetes never kills a pod mid-drain (ADR 0004); an
explicit value below that fails the render.
*/}}
{{- define "app.graceSeconds" -}}
{{- $drain := include "app.durationSeconds" (list "config.shutdownDrain" .Values.config.shutdownDrain) | int64 -}}
{{- $shutdown := include "app.durationSeconds" (list "config.shutdownTimeout" .Values.config.shutdownTimeout) | int64 -}}
{{- $min := add $drain $shutdown 5 -}}
{{- $set := .Values.terminationGracePeriodSeconds -}}
{{- if kindIs "invalid" $set -}}
{{- $min -}}
{{- else if not (regexMatch "^[0-9]+$" (toString $set)) -}}
{{- fail (printf "terminationGracePeriodSeconds: %v is not a whole number of seconds" $set) -}}
{{- else if lt (int64 $set) $min -}}
{{- fail (printf "terminationGracePeriodSeconds is %d but must be at least %d (config.shutdownDrain + config.shutdownTimeout + 5s, ADR 0004)" (int64 $set) $min) -}}
{{- else -}}
{{- int64 $set -}}
{{- end -}}
{{- end -}}

{{/*
app.quantityBytes: a Kubernetes memory quantity ("128Mi", "500M", or a
plain number of bytes) in bytes. Fractions and exponents fail the render.
*/}}
{{- define "app.quantityBytes" -}}
{{- $v := . -}}
{{- if and (kindIs "float64" $v) (ne (float64 (int64 $v)) $v) -}}
{{- fail (printf "resources.limits.memory: %v is not a whole number of bytes" $v) -}}
{{- end -}}
{{- if or (kindIs "float64" $v) (kindIs "int64" $v) (kindIs "int" $v) -}}
{{- $v = printf "%d" (int64 $v) -}}
{{- end -}}
{{- if not (regexMatch "^[0-9]+(Ki|Mi|Gi|Ti|k|M|G|T)?$" $v) -}}
{{- fail (printf "resources.limits.memory: %q is not supported; use a whole number with Ki, Mi, Gi, Ti, k, M, G or T" $v) -}}
{{- end -}}
{{- $units := dict "" 1 "k" 1000 "M" 1000000 "G" 1000000000 "T" 1000000000000 "Ki" 1024 "Mi" 1048576 "Gi" 1073741824 "Ti" 1099511627776 -}}
{{- mul (regexFind "^[0-9]+" $v | int64) (index $units (regexReplaceAll "^[0-9]+" $v "")) -}}
{{- end -}}

{{- define "app.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "app.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{/*
app.metricsPort: the port number from config.metricsAddr (":9464",
"0.0.0.0:9100"), or empty when metrics are off. Fails on an address
without a port, port 0, or the http port: the first two can't be
scraped, and the app refuses the last at startup.
*/}}
{{- define "app.metricsPort" -}}
{{- $addr := .Values.config.metricsAddr | default "" | toString -}}
{{- if $addr -}}
{{- $port := regexFind ":[0-9]+$" $addr | trimPrefix ":" -}}
{{- if not $port -}}
{{- fail (printf "config.metricsAddr %q must end in :<port>, or be empty to turn metrics off" $addr) -}}
{{- end -}}
{{- if eq (atoi $port) 0 -}}
{{- fail (printf "config.metricsAddr %q: port 0 can't be scraped; pick a fixed port" $addr) -}}
{{- end -}}
{{- if eq (atoi $port) 8080 -}}
{{- fail (printf "config.metricsAddr %q uses the http port 8080; the app refuses to serve metrics publicly" $addr) -}}
{{- end -}}
{{- $port -}}
{{- end -}}
{{- end -}}
