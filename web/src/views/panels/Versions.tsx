import { ChevronRight, RotateCcw, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { rawUrl } from '../../lib/api'
import { type FileVersion, type VersionComparison, versionRawUrl, versionsApi } from '../../lib/api-versions'
import { formatBytes, plural, timeAgo } from '../../lib/format'
import { changed, toast, toastError } from '../../lib/store'
import { Button, useConfirm } from '../../ui'
import type { AssetPanelProps } from '.'

/** Image previews of a version next to the current file, with what differs. */
function Compare({ assetId, version }: { assetId: string; version: FileVersion }) {
  const [cmp, setCmp] = useState<VersionComparison | null>(null)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let live = true
    versionsApi
      .compare(assetId, version.id)
      .then((c) => live && setCmp(c))
      .catch(() => live && setFailed(true))
    return () => {
      live = false
    }
  }, [assetId, version.id])

  if (failed) return <p className="muted">The comparison could not be loaded.</p>
  if (!cmp) return <p className="muted">Loading…</p>
  const isImage = version.kind === 'image'
  return (
    <div className="stack" style={{ gap: 'var(--sp-2)' }}>
      <p className="muted">{cmp.summary}</p>
      {isImage && (
        <div className="row-wrap" style={{ alignItems: 'flex-start' }}>
          <figure className="stack" style={{ gap: 'var(--sp-1)', margin: 0 }}>
            <div className="checker" style={{ maxWidth: 220 }}>
              <img src={versionRawUrl(assetId, version.id)} alt={`Earlier version of ${version.filename}`} style={{ maxWidth: '100%', display: 'block' }} />
            </div>
            <figcaption className="faint">Earlier</figcaption>
          </figure>
          {cmp.current && (
            <figure className="stack" style={{ gap: 'var(--sp-1)', margin: 0 }}>
              <div className="checker" style={{ maxWidth: 220 }}>
                <img src={rawUrl(assetId, cmp.current.filename) + `?v=${cmp.current.sha256.slice(0, 12)}`} alt={`Current ${cmp.current.filename}`} style={{ maxWidth: '100%', display: 'block' }} />
              </div>
              <figcaption className="faint">Current</figcaption>
            </figure>
          )}
        </div>
      )}
    </div>
  )
}

/** Asset drawer panel: earlier contents of replaced files, to compare and restore. Nothing when there are none. */
export function VersionsPanel({ asset, onChange }: AssetPanelProps) {
  const confirm = useConfirm()
  const [items, setItems] = useState<FileVersion[]>([])
  const [open, setOpen] = useState(false)
  const [comparing, setComparing] = useState('')
  const [busy, setBusy] = useState('')

  useEffect(() => {
    let live = true
    setComparing('')
    versionsApi
      .list(asset.id)
      .then((l) => live && setItems(l.items))
      .catch(() => live && setItems([]))
    return () => {
      live = false
    }
  }, [asset.id, asset.updated_at])

  if (items.length === 0) return null

  const restore = async (v: FileVersion) => {
    if (!(await confirm({ title: 'Restore this version?', message: `“${v.filename}” goes back to the content from ${timeAgo(v.created_at)}. The content it has now is kept as a version.`, confirmLabel: 'Restore' }))) return
    setBusy(v.id)
    try {
      onChange(await versionsApi.restore(asset.id, v.id))
      toast('Version restored')
      changed('assets')
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const remove = async (v: FileVersion) => {
    if (!(await confirm({ title: 'Delete this version?', message: `The earlier content of “${v.filename}” will be removed from disk. This cannot be undone.`, confirmLabel: 'Delete', danger: true }))) return
    setBusy(v.id)
    try {
      setItems((await versionsApi.remove(asset.id, v.id)).items)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }

  return (
    <section className="stack" aria-label="Versions">
      <button type="button" className="disclosure" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <ChevronRight aria-hidden />
        <span className="eyebrow">Versions</span>
        <span className="faint">{plural(items.length, 'earlier version')}</span>
      </button>
      {open && (
        <ul className="stack" style={{ gap: 'var(--sp-3)', listStyle: 'none', padding: 0, margin: 0 }}>
          {items.map((v) => (
            <li key={v.id} className="stack" style={{ gap: 'var(--sp-2)' }}>
              <div className="row-wrap">
                <span className="truncate">{v.filename}</span>
                <span className="faint">
                  {formatBytes(v.size)}
                  {v.width ? ` · ${v.width}×${v.height}` : ''} · replaced {timeAgo(v.replaced_at)}
                  {v.replaced_by ? ` by ${v.replaced_by}` : ''}
                </span>
              </div>
              <div className="row-wrap">
                <Button size="sm" onClick={() => setComparing((c) => (c === v.id ? '' : v.id))}>
                  {comparing === v.id ? 'Hide comparison' : 'Compare'}
                </Button>
                <Button size="sm" icon={RotateCcw} busy={busy === v.id} onClick={() => restore(v)}>
                  Restore
                </Button>
                <Button size="sm" variant="ghost" icon={Trash2} iconOnly aria-label={`Delete version of ${v.filename}`} busy={busy === v.id} onClick={() => remove(v)} />
              </div>
              {comparing === v.id && <Compare assetId={asset.id} version={v} />}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
