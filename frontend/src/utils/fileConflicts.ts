export type FileConflictStrategy = 'overwrite' | 'skip' | 'rename'

export interface FileConflict {
  path: string
  kind: 'overwrite' | 'merge' | 'incompatible'
  revision: string
}
