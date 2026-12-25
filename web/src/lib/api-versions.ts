import type { Asset, AssetFile } from './types'
import { get, post, request, seg } from './api'

// Version history of replaced files. Mirrors internal/hoard/versions.go.

export interface FileVersion {
  id: string
  filename: string
  mime: string
  size: number
  sha256: string
  width?: number
  height?: number
  kind: string
  created_at: string
  replaced_at: string
  replaced_by?: string
}

export interface VersionList {
  items: FileVersion[]
  limit_per_file: number
}

export interface VersionComparison {
  version: FileVersion
  current?: AssetFile
  identical: boolean
  size_delta: number
  resized: boolean
  summary: string
}

const base = (id: string) => `/assets/${seg(id)}/versions`

export const versionsApi = {
  list: (id: string) => get<VersionList>(base(id)),
  compare: (id: string, vid: string) => get<VersionComparison>(`${base(id)}/${seg(vid)}/compare`),
  restore: (id: string, vid: string) => post<Asset>(`${base(id)}/${seg(vid)}/restore`),
  remove: (id: string, vid: string) => request<VersionList>('DELETE', `${base(id)}/${seg(vid)}`),
}

export const versionRawUrl = (id: string, vid: string) => `/api/v1/assets/${seg(id)}/versions/${seg(vid)}/raw`
