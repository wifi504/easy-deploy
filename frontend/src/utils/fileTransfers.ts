import { sha256 } from '@noble/hashes/sha2.js'
import { bytesToHex } from '@noble/hashes/utils.js'

export const transferEndpoint = '/api/v1/files/transfers'

export async function transferResponse(response: Response) {
  if (!response.ok)
    throw new Error((await response.json().catch(() => null))?.error || '文件传输请求失败')
  return response
}

export function transferRate(mbps?: number) {
  return mbps
    ? Math.max(1, Math.floor(mbps * 125000))
    : 0
}

export function transferSize(bytes: number) {
  return new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 2 }).format(bytes / (bytes >= 1048576
    ? 1048576
    : bytes >= 1024
      ? 1024
      : 1))
    + (bytes >= 1048576
      ? ' MiB'
      : bytes >= 1024
        ? ' KiB'
        : ' B')
}

export async function digestFilePart(part: Blob) {
  const hash = sha256.create()
  const reader = part.stream().getReader()
  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done)
        return bytesToHex(hash.digest())
      hash.update(value)
    }
  }
  finally {
    reader.releaseLock()
  }
}

export function transferRequestId() {
  return bytesToHex(crypto.getRandomValues(new Uint8Array(16)))
}

export async function fileFingerprint(file: File) {
  const head = file.slice(0, 65536)
  const tail = file.slice(Math.max(0, file.size - 65536))
  return digestFilePart(new Blob([
    String(file.size),
    ':',
    String(file.lastModified),
    ':',
    head,
    tail,
  ]))
}

export function supportsPacedUpload() {
  const navigation = performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming | undefined
  if (!navigation || !['h2', 'h3'].includes(navigation.nextHopProtocol))
    return false
  try {
    let duplex = false
    const options = {
      method: 'POST',
      body: new ReadableStream(),
      get duplex() {
        duplex = true
        return 'half'
      },
    }
    const request = new Request(location.href, options)
    return duplex && !request.headers.has('Content-Type')
  }
  catch {
    return false
  }
}

export function waitForTransfer(milliseconds: number, signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    signal.throwIfAborted()
    let timer: ReturnType<typeof setTimeout>
    function abort() {
      clearTimeout(timer)
      reject(signal.reason)
    }
    timer = setTimeout(() => {
      signal.removeEventListener('abort', abort)
      resolve()
    }, milliseconds)
    signal.addEventListener('abort', abort, { once: true })
  })
}
export function uploadPart(url: string, part: Blob, offset: number, checksum: string, signal: AbortSignal, progress: (loaded: number) => void, streamRate = 0): Promise<{ offset: number }> {
  if (streamRate > 0) {
    let sent = 0
    const stream = new ReadableStream<Uint8Array>({
      async pull(controller) {
        const end = Math.min(part.size, sent + Math.max(1, Math.min(32768, Math.floor(streamRate / 10))))
        const data = await part.slice(sent, end).arrayBuffer()
        await waitForTransfer(data.byteLength / streamRate * 1000, signal)
        controller.enqueue(new Uint8Array(data))
        sent = end
        progress(sent)
        if (sent === part.size)
          controller.close()
      },
    })
    const options = {
      method: 'PATCH',
      headers: {
        'Upload-Offset': String(offset),
        'Upload-Length': String(part.size),
        'Upload-SHA256': checksum,
      },
      body: stream,
      duplex: 'half',
      signal,
    }
    return fetch(url, options).then(transferResponse).then(response => response.json())
  }
  return new Promise<{ offset: number }>((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    const abort = () => xhr.abort()
    if (signal.aborted) {
      reject(signal.reason)
      return
    }
    xhr.open('PATCH', url)
    xhr.responseType = 'json'
    xhr.setRequestHeader('Upload-Offset', String(offset))
    xhr.setRequestHeader('Upload-Length', String(part.size))
    xhr.setRequestHeader('Upload-SHA256', checksum)
    xhr.upload.onprogress = event => progress(event.loaded)
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300)
        resolve(xhr.response)
      else
        reject(new Error(xhr.response?.error || '分片上传失败'))
    }
    xhr.onerror = () => reject(new Error('网络连接中断'))
    xhr.onabort = () => reject(signal.reason)
    xhr.onloadend = () => signal.removeEventListener('abort', abort)
    signal.addEventListener('abort', abort, { once: true })
    xhr.send(part)
  })
}
