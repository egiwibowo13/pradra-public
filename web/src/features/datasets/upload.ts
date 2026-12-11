import type { components } from '../../api/schema'
import { useAuthStore } from '../../stores/auth'

type Dataset = components['schemas']['Dataset']

export interface UploadParams {
  workspaceId: string
  name: string
  description?: string
  source?: string
  file: File
  onProgress?: (loaded: number, total: number) => void
}

// Multipart upload is not comfortably typed by openapi-fetch (the generated
// body shape is a JSON object with a binary string field), so we post the
// FormData directly with the bearer token and track progress via
// XMLHttpRequest. The 401 rotation path is handled by the shared api client
// for regular JSON calls; uploads happen mid-session and re-auth is rare.
export function uploadDataset(params: UploadParams): Promise<Dataset> {
  return new Promise((resolve, reject) => {
    const form = new FormData()
    form.append('workspace_id', params.workspaceId)
    form.append('name', params.name)
    if (params.description) form.append('description', params.description)
    form.append('source', params.source ?? 'upload')
    form.append('file', params.file)

    const xhr = new XMLHttpRequest()
    xhr.open('POST', '/api/v1/datasets')
    const token = useAuthStore.getState().accessToken
    if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) params.onProgress?.(e.loaded, e.total)
    }
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          const body = JSON.parse(xhr.responseText) as { data: Dataset }
          resolve(body.data)
        } catch {
          reject(new Error('Invalid response from server'))
        }
      } else {
        let msg = 'Upload failed'
        try {
          const body = JSON.parse(xhr.responseText) as {
            error?: { message?: string }
          }
          if (body.error?.message) msg = body.error.message
        } catch {
          // keep default
        }
        reject(new Error(msg))
      }
    }
    xhr.onerror = () => reject(new Error('Network error during upload'))
    xhr.send(form)
  })
}
