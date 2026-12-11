import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { BatchSubmitDialog } from './BatchSubmitDialog'

const WS_ID = '00000000-0000-0000-0000-0000000000w1'
const CAP_ID = '00000000-0000-0000-0000-0000000000c1'
const JOB_ID = '00000000-0000-0000-0000-0000000000b1'

function renderDialog(onSubmitted = vi.fn()) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={queryClient}>
      <BatchSubmitDialog
        open
        onOpenChange={vi.fn()}
        workspaceId={WS_ID}
        capabilityId={CAP_ID}
        onSubmitted={onSubmitted}
      />
    </QueryClientProvider>,
  )
  return onSubmitted
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('BatchSubmitDialog', () => {
  it('submits inline records and reports the queued job', async () => {
    seedAuth()
    const user = userEvent.setup()
    const fetchMock = vi.fn(async (_input: Request | string) =>
      jsonResponse({
        job_id: JOB_ID,
        status: 'queued',
        status_url: `/api/v1/batch-predictions/${JOB_ID}`,
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    const onSubmitted = renderDialog()

    // paste, not type: userEvent.type reads `{` as a key descriptor.
    await user.click(screen.getByLabelText('Records'))
    await user.paste('[{"age": 30}]')
    await user.click(screen.getByRole('button', { name: 'Submit' }))

    expect(onSubmitted).toHaveBeenCalledWith(JOB_ID)
    const req = fetchMock.mock.calls[0][0] as Request
    expect(new URL(req.url).pathname).toBe(`/api/v1/predict/${CAP_ID}/batch`)
  })

  // The 10k cap is enforced client-side so a large paste never leaves the
  // browser only to come back a 422.
  it('rejects more than the inline row limit without calling the API', async () => {
    seedAuth()
    const user = userEvent.setup()
    const fetchMock = vi.fn(async () => jsonResponse({}))
    vi.stubGlobal('fetch', fetchMock)
    renderDialog()

    const tooMany = JSON.stringify(Array.from({ length: 10_001 }, () => ({ age: 1 })))
    // paste, not type: typing 10k records character by character is glacial
    await user.click(screen.getByLabelText('Records'))
    await user.paste(tooMany)
    await user.click(screen.getByRole('button', { name: 'Submit' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(/exceeds the inline limit/)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('rejects malformed JSON without calling the API', async () => {
    seedAuth()
    const user = userEvent.setup()
    const fetchMock = vi.fn(async () => jsonResponse({}))
    vi.stubGlobal('fetch', fetchMock)
    renderDialog()

    await user.click(screen.getByLabelText('Records'))
    await user.paste('{ nope')
    await user.click(screen.getByRole('button', { name: 'Submit' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Not valid JSON.')
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('surfaces the API error message, including 422 field details', async () => {
    seedAuth()
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        jsonResponse(
          {
            error: {
              code: 'VALIDATION_FAILED',
              message: 'input does not match capability contract',
              details: [{ field: 'inputs.age', issue: 'is required' }],
            },
          },
          422,
        ),
      ),
    )
    renderDialog()

    await user.click(screen.getByLabelText('Records'))
    await user.paste('[{"label": "x"}]')
    await user.click(screen.getByRole('button', { name: 'Submit' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('inputs.age: is required')
  })

  it('switches to the upload mode and refuses an unsupported extension', async () => {
    seedAuth()
    // The `accept` attribute already filters the picker, and userEvent honours
    // it by default. Turn that off so the component's own guard is what runs —
    // it is the one that also covers drag-drop and programmatic selection.
    const user = userEvent.setup({ applyAccept: false })
    renderDialog()

    await user.click(screen.getByLabelText('Upload file'))
    const input = screen.getByLabelText('File')
    expect(input).toHaveAttribute('accept', '.csv,.jsonl')
    await user.upload(
      input,
      new File(['x'], 'scores.parquet', { type: 'application/octet-stream' }),
    )

    expect(await screen.findByRole('alert')).toHaveTextContent('Choose a .csv or .jsonl file.')
    expect(screen.getByRole('button', { name: 'Submit' })).toBeDisabled()
  })

  it('accepts a .csv file for upload', async () => {
    seedAuth()
    const user = userEvent.setup()
    renderDialog()

    await user.click(screen.getByLabelText('Upload file'))
    await user.upload(
      screen.getByLabelText('File'),
      new File(['age\n30\n'], 'scores.csv', { type: 'text/csv' }),
    )

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Submit' })).toBeEnabled()
  })
})
