import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, errorDetails, errorMessage } from '../../../api/client'
import { Button } from '../../../components/ui/button'
import { Label } from '../../../components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../../components/ui/select'
import type { PromptPreview } from '../../../features/generative/generative'

// PlaygroundTab tests a prompt version against sample inputs. It is a DRAFT call
// (backend POST .../preview): the pinned model is invoked, but nothing is logged
// to prediction history and no serving budget is charged — so an author can
// iterate on an unactivated version before deploying it. The result is clearly
// labeled "draft".
export function PlaygroundTab({ capabilityId }: { capabilityId: string }) {
  const [version, setVersion] = useState<string>('')
  const [inputsText, setInputsText] = useState('{\n  \n}')
  const [parseError, setParseError] = useState<string | null>(null)
  const [result, setResult] = useState<PromptPreview | null>(null)

  const listQuery = useQuery({
    queryKey: ['prompts', capabilityId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}/prompts', {
        params: { path: { id: capabilityId }, query: { page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load prompt versions')
      return data.data ?? []
    },
  })

  const previewMutation = useMutation({
    mutationFn: async () => {
      let inputs: Record<string, unknown> = {}
      try {
        inputs = inputsText.trim() ? JSON.parse(inputsText) : {}
      } catch {
        throw new Error('Inputs must be valid JSON')
      }
      const { data, error } = await api.POST(
        '/api/v1/capabilities/{id}/prompts/{version}/preview',
        {
          params: { path: { id: capabilityId, version: Number(version) } },
          body: { inputs },
        },
      )
      if (error || !data) {
        const details = errorDetails(error)
        throw new Error(details[0] || errorMessage(error, 'Preview failed'))
      }
      return data.data
    },
    onSuccess: (data) => {
      setParseError(null)
      setResult(data)
    },
    onError: (e: Error) => {
      setParseError(e.message)
      setResult(null)
    },
  })

  const versions = listQuery.data ?? []

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">
        Test a prompt version against sample input. This is a <strong>draft</strong> call — it is
        not logged and does not count against the serving budget.
      </p>

      <div className="grid gap-3 sm:grid-cols-2">
        <div>
          <Label htmlFor="pg-version">Prompt version</Label>
          <Select value={version} onValueChange={setVersion}>
            <SelectTrigger id="pg-version">
              <SelectValue placeholder="Choose a version…" />
            </SelectTrigger>
            <SelectContent>
              {versions.map((v) => (
                <SelectItem key={v.id} value={String(v.version)}>
                  v{v.version}
                  {v.active ? ' (active)' : ''}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>

      <div>
        <Label htmlFor="pg-inputs">Inputs (JSON)</Label>
        <textarea
          id="pg-inputs"
          className="w-full rounded-md border border-input bg-background p-2 font-mono text-xs"
          rows={6}
          value={inputsText}
          onChange={(e) => setInputsText(e.target.value)}
        />
      </div>

      {parseError ? <p className="text-sm text-danger-fg">{parseError}</p> : null}

      <Button
        disabled={!version || previewMutation.isPending}
        onClick={() => previewMutation.mutate()}
      >
        {previewMutation.isPending ? 'Running…' : 'Run preview'}
      </Button>

      {result ? (
        <section className="space-y-3 rounded-lg border border-border p-4">
          <div className="flex items-center gap-2">
            <h3 className="text-sm font-semibold text-foreground">
              Result (v{result.prompt_version})
            </h3>
            <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground">
              draft
            </span>
          </div>
          <div>
            <div className="text-xs text-muted-foreground">Rendered prompt</div>
            <pre className="mt-1 whitespace-pre-wrap rounded bg-muted p-2 text-xs">
              {result.rendered_prompt}
            </pre>
          </div>
          <div>
            <div className="text-xs text-muted-foreground">Output</div>
            <pre className="mt-1 overflow-x-auto rounded bg-muted p-2 text-xs">
              {JSON.stringify(result.output, null, 2)}
            </pre>
          </div>
          <div className="text-xs text-muted-foreground">
            model: <span className="font-mono">{result.model_identifier}</span>
            {result.usage
              ? ` · tokens in/out: ${result.usage.input_tokens ?? 0}/${result.usage.output_tokens ?? 0}`
              : ''}
          </div>
        </section>
      ) : null}
    </div>
  )
}
