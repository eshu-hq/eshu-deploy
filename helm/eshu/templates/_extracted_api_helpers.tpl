{{/*
Extracted eshu-api graceful drain (Refs eshu-hq/eshu-deploy#58; binary side
eshu-hq/eshu-api#507).

On SIGTERM the binary flips /readyz to 503 "draining", waits
ESHU_API_DRAIN_READINESS_DELAY so endpoint removal propagates, then drains
in-flight requests for up to ESHU_API_DRAIN_BUDGET. The kubelet sends SIGKILL
when terminationGracePeriodSeconds expires, so the grace period must cover:

  readinessDelaySeconds + budgetSeconds + 25

where 25 = 5 s forced settle after the budget + 5 s pool close + 15 s margin
(eshu-api docs/guides/operate.md). A SIGKILL mid-drain strands ledger keys.
The values schema mirrors the binary bounds (delay 0..60, budget 57..600), so
a bad value fails the render instead of refusing the boot. JSON Schema cannot
sum two fields, so the grace-period floor is checked here.
*/}}
{{- define "eshu.extractedApiMinTerminationGracePeriodSeconds" -}}
{{- $drain := .Values.extractedApi.drain -}}
{{- add (int $drain.readinessDelaySeconds) (int $drain.budgetSeconds) 25 -}}
{{- end -}}

{{/*
Grace period for the extracted-api pod: derived from the drain values when
extractedApi.terminationGracePeriodSeconds is null or unset, otherwise the
override, which must not be below the derived minimum.
*/}}
{{- define "eshu.extractedApiTerminationGracePeriodSeconds" -}}
{{- $min := include "eshu.extractedApiMinTerminationGracePeriodSeconds" . | int -}}
{{- $override := .Values.extractedApi.terminationGracePeriodSeconds -}}
{{- if kindIs "invalid" $override -}}
{{- $min -}}
{{- else -}}
{{- if lt (int $override) $min -}}
{{- fail (printf "extractedApi.terminationGracePeriodSeconds=%d is below the %d s drain minimum (drain.readinessDelaySeconds + drain.budgetSeconds + 25); raise it or leave it unset to derive it" (int $override) $min) -}}
{{- end -}}
{{- int $override -}}
{{- end -}}
{{- end -}}

{{/*
Render-time guard for the extracted-api drain. The chart pins both drain env
vars from extractedApi.drain so the grace period is computed from what the
pod runs, never from a binary default; setting them anywhere else would
duplicate the entry or drift from the grace period.
*/}}
{{- define "eshu.validate.extractedApi" -}}
{{- if .Values.extractedApi.enabled -}}
{{- range $name := list "ESHU_API_DRAIN_READINESS_DELAY" "ESHU_API_DRAIN_BUDGET" -}}
{{- if or (hasKey (default (dict) $.Values.env) $name) (hasKey (default (dict) $.Values.extractedApi.env) $name) -}}
{{- fail (printf "%s is set from extractedApi.drain; remove it from env and extractedApi.env" $name) -}}
{{- end -}}
{{- range $entry := default (list) $.Values.extractedApi.extraEnv -}}
{{- if eq (toString (get $entry "name")) $name -}}
{{- fail (printf "%s is set from extractedApi.drain; remove it from extractedApi.extraEnv" $name) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $_ := include "eshu.extractedApiTerminationGracePeriodSeconds" . -}}
{{- end -}}
{{- end -}}
