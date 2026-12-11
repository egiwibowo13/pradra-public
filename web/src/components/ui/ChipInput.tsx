import { useState, type KeyboardEvent } from 'react'
import { X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Input } from './input'

interface ChipInputProps {
  id?: string
  values: string[]
  onChange: (next: string[]) => void
  placeholder?: string
  /** Renders each chip in a monospace face — for regular expressions. */
  mono?: boolean
  /** Per-chip error text, keyed by index. A chip with an error is outlined. */
  errors?: Record<number, string>
  disabled?: boolean
}

// ChipInput edits a list of short strings (routing keywords, regex patterns).
//
// Entries are committed on Enter, Tab or comma, and Backspace in an empty
// field removes the last one — the ordinary tag-input contract. Duplicates are
// dropped silently rather than refused: adding a keyword that is already there
// is a no-op, not an error worth a message.
//
// Errors are per index because the server reports them that way
// (`routing.patterns[2]: invalid regular expression: …`). Showing which chip
// was rejected is the whole point — an invalid regex reported against the
// whole field leaves the operator re-reading eight patterns.
export function ChipInput({
  id,
  values,
  onChange,
  placeholder,
  mono,
  errors,
  disabled,
}: ChipInputProps) {
  const [draft, setDraft] = useState('')

  const commit = (raw: string) => {
    const value = raw.trim()
    if (!value || values.includes(value)) {
      setDraft('')
      return
    }
    onChange([...values, value])
    setDraft('')
  }

  const remove = (index: number) => onChange(values.filter((_, i) => i !== index))

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter' || e.key === 'Tab' || e.key === ',') {
      if (!draft.trim()) return
      // Enter inside a dialog would otherwise submit the form; a comma is a
      // separator here, not a character.
      e.preventDefault()
      commit(draft)
      return
    }
    if (e.key === 'Backspace' && draft === '' && values.length > 0) {
      remove(values.length - 1)
    }
  }

  return (
    <div>
      <div className="flex flex-wrap items-center gap-1.5">
        {values.map((v, i) => (
          <span
            key={`${v}-${i}`}
            className={cn(
              'inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-xs',
              mono && 'font-mono',
              errors?.[i] ? 'border-destructive text-destructive' : 'border-border',
            )}
          >
            {v}
            {disabled ? null : (
              <button
                type="button"
                aria-label={`Remove ${v}`}
                className="text-muted-foreground hover:text-foreground"
                onClick={() => remove(i)}
              >
                <X aria-hidden className="size-3" />
              </button>
            )}
          </span>
        ))}
        {values.length === 0 && disabled ? (
          <span className="text-muted-foreground text-xs">None</span>
        ) : null}
      </div>
      {disabled ? null : (
        <Input
          id={id}
          className={cn('mt-2', mono && 'font-mono')}
          value={draft}
          placeholder={placeholder}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={onKeyDown}
          // Committing on blur too: an operator who types a value and clicks
          // Save straight away means to keep it, and losing it silently is the
          // worst possible reading of that gesture.
          onBlur={() => commit(draft)}
        />
      )}
      {Object.entries(errors ?? {}).map(([i, msg]) => (
        <p key={i} role="alert" className="text-destructive mt-1 text-xs">
          {values[Number(i)] ? `“${values[Number(i)]}” — ` : ''}
          {msg}
        </p>
      ))}
    </div>
  )
}
