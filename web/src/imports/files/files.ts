import { i18n } from '../../i18n'
import type { Item } from './copying'

const mega = 1024 * 1024
/** Megabytes as people write them. Less than a tenth of one is shown as that. */
export const showSize = (bytes: number) => new Intl.NumberFormat(i18n.global.locale.value, { style: 'unit', unit: 'megabyte', unitDisplay: 'long', maximumFractionDigits: 1 }).format(bytes ? Math.max(bytes / mega, 0.1) : 0)
export const sum = (files: Item[]) => files.reduce((all, f) => all + f.size, 0)

/** Names a file and its person. Each name has its own direction, whatever is around it. */
export const apart = (person: string, file: string) => `\u2068${person}\u2069: \u2068${file}\u2069`

/** Where a category goes: one of ours, `new`, or nothing to leave it out. */
export interface Going { to: string; medical: '' | 'yes' | 'no' }
export interface Ours { id: string; name: string; isMedical: boolean; archived: boolean }

/** Why a file can't be copied, or nothing. */
export const unable = (f: Item) => (!f.size ? 'empty' : f.size > 25 * mega ? 'tooLarge' : '')
