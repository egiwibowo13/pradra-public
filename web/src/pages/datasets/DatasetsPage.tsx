import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useNavigate } from 'react-router-dom'
import { z } from 'zod'
import { api } from '../../api/client'
import type { components } from '../../api/schema'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../components/ui/dialog'
import { formatBytes } from '../../features/datasets/stats'
import { uploadDataset } from '../../features/datasets/upload'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { SampleBadge } from '../../components/onboarding/SampleBadge'
import { PageHeader } from '../../components/layout/PageHeader'

type Dataset = components['schemas']['Dataset']

const uploadSchema = z.object({
  name: z.string().min(1, 'Name is required'),
  description: z.string().optional(),
})
type UploadForm = z.infer<typeof uploadSchema>

export function DatasetsPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const workspaceId = useRequiredWorkspace()
  const { workspaceName } = useContextStore()
  const [page, setPage] = useState(1)
  const [uploadOpen, setUploadOpen] = useState(false)
  const [file, setFile] = useState<File | null>(null)
  const [progress, setProgress] = useState<number>(0)
  const [dragOver, setDragOver] = useState(false)
  const fileInputRef = useRef<HTMLInputElement>(null)

  const { data, isLoading, isError } = useQuery({
    queryKey: ['datasets', workspaceId, page],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/datasets', {
        params: { query: { workspace_id: workspaceId, page, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load datasets')
      return data
    },
  })

  const form = useForm<UploadForm>({ resolver: zodResolver(uploadSchema), mode: 'onBlur' })

  const uploadMutation = useMutation({
    mutationFn: async (values: UploadForm) => {
      if (!file) throw new Error('Select a CSV file')
      return uploadDataset({
        workspaceId,
        name: values.name,
        description: values.description,
        file,
        onProgress: (loaded, total) => setProgress(Math.round((loaded / total) * 100)),
      })
    },
    onSuccess: (ds) => {
      toast.success('Dataset uploaded', ds.name)
      setUploadOpen(false)
      setFile(null)
      setProgress(0)
      form.reset()
      void queryClient.invalidateQueries({ queryKey: ['datasets', workspaceId] })
    },
    onError: (err) => toast.error('Upload failed', err.message),
  })

  function handleDrop(e: React.DragEvent) {
    e.preventDefault()
    setDragOver(false)
    const dropped = e.dataTransfer.files[0]
    if (dropped) setFile(dropped)
  }

  const columns: Column<Dataset>[] = [
    {
      key: 'name',
      header: 'Name',
      render: (d) => (
        <span className="flex items-center gap-2">
          <span className="font-medium">{d.name}</span>
          {d.is_sample ? <SampleBadge /> : null}
        </span>
      ),
    },
    { key: 'format', header: 'Format', render: (d) => <code className="text-xs">{d.format}</code> },
    {
      key: 'rows',
      header: 'Rows',
      className: 'text-muted-foreground',
      render: (d) => d.row_count.toLocaleString(),
    },
    {
      key: 'size',
      header: 'Size',
      className: 'text-muted-foreground',
      render: (d) => formatBytes(d.size_bytes),
    },
    { key: 'status', header: 'Status', render: (d) => <StatusBadge status={d.status} /> },
    {
      key: 'updated_at',
      header: 'Updated',
      className: 'text-muted-foreground',
      render: (d) => new Date(d.updated_at).toLocaleDateString(),
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to browse datasets." />
    )
  }

  return (
    <div>
      <PageHeader
        title="Datasets"
        description={workspaceName ? `Workspace: ${workspaceName}` : undefined}
        actions={<Button onClick={() => setUploadOpen(true)}>Upload dataset</Button>}
      />

      <div className="mt-6">
        <DataTable
          columns={columns}
          rows={data?.data}
          rowKey={(d) => d.id}
          onRowClick={(d) => navigate(`/datasets/${d.id}`)}
          isLoading={isLoading}
          isError={isError}
          emptyTitle="No datasets yet"
          emptyDescription="Upload a CSV to start. Datasets are validated and profiled automatically."
        />
        <PaginationBar page={data?.page} onPageChange={setPage} />
      </div>

      <Dialog open={uploadOpen} onOpenChange={setUploadOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Upload dataset (CSV)</DialogTitle>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={form.handleSubmit((values) => uploadMutation.mutate(values))}
              noValidate
            >
              <div>
                <label htmlFor="ds-name" className="block text-sm font-medium text-foreground">
                  Name <span aria-hidden="true">*</span>
                </label>
                <input
                  id="ds-name"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...form.register('name')}
                />
                {form.formState.errors.name ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {form.formState.errors.name.message}
                  </p>
                ) : null}
              </div>
              <div>
                <label htmlFor="ds-desc" className="block text-sm font-medium text-foreground">
                  Description
                </label>
                <textarea
                  id="ds-desc"
                  rows={2}
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...form.register('description')}
                />
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">
                  File <span aria-hidden="true">*</span>
                </span>
                <div
                  role="button"
                  tabIndex={0}
                  onClick={() => fileInputRef.current?.click()}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') fileInputRef.current?.click()
                  }}
                  onDragOver={(e) => {
                    e.preventDefault()
                    setDragOver(true)
                  }}
                  onDragLeave={() => setDragOver(false)}
                  onDrop={handleDrop}
                  className={`mt-2 cursor-pointer rounded-md border-2 border-dashed p-4 text-center text-sm ${
                    dragOver ? 'border-input bg-muted' : 'border-input'
                  }`}
                >
                  {file ? (
                    <span className="font-medium text-foreground">{file.name}</span>
                  ) : (
                    <span className="text-muted-foreground">
                      Drag &amp; drop a CSV here, or click to choose
                    </span>
                  )}
                </div>
                <input
                  ref={fileInputRef}
                  type="file"
                  accept=".csv,text/csv"
                  className="hidden"
                  onChange={(e) => {
                    const f = e.target.files?.[0]
                    if (f) setFile(f)
                  }}
                />
              </div>
              {uploadMutation.isPending ? (
                <div>
                  <div className="h-2 w-full overflow-hidden rounded-full bg-border">
                    <div
                      className="h-full bg-primary transition-all"
                      style={{ width: `${progress}%` }}
                    />
                  </div>
                  <p className="mt-1 text-xs text-muted-foreground">{progress}%</p>
                </div>
              ) : null}
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button type="submit" disabled={uploadMutation.isPending || !file}>
                  {uploadMutation.isPending ? 'Uploading…' : 'Upload'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
