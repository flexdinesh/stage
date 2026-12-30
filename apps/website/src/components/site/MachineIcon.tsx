import './machine-icon.css'

// The app's machine icons and colors (packages/app/src/components/icons.tsx MACHINE_SHAPES), copied because the site
// cannot import @stage/*; keep them in step when an app icon changes.

export type MachineLook = 'mac' | 'arch' | 'mini'

const apple =
  'M12.152 6.896c-.948 0-2.415-1.078-3.96-1.04-2.04.027-3.91 1.183-4.961 3.014-2.117 3.675-.546 9.103 1.519 12.09 1.013 1.454 2.208 3.09 3.792 3.039 1.52-.065 2.09-.987 3.935-.987 1.831 0 2.35.987 3.96.948 1.637-.026 2.676-1.48 3.676-2.948 1.156-1.688 1.636-3.325 1.662-3.415-.039-.013-3.182-1.221-3.22-4.857-.026-3.04 2.48-4.494 2.597-4.559-1.429-2.09-3.623-2.324-4.39-2.376-2-.156-3.675 1.09-4.61 1.09zM15.53 3.83c.843-1.012 1.4-2.427 1.245-3.83-1.207.052-2.662.805-3.532 1.818-.78.896-1.454 2.338-1.273 3.714 1.338.104 2.715-.688 3.559-1.701'
const arch =
  'M11.39 1.6C8.6 9 5 15.4 1.2 22C4 20.4 6.6 19.4 9 19C8.7 15.6 10 13.3 11.7 13.3C13.4 13.3 14.6 15.6 14.2 19C16.8 19.5 19.4 20.5 22 22C18 14.8 14 7.6 11.39 1.6z'

/** A machine's icon in its own color; decorative beside the machine's name. */
export function MachineIcon({ look, size = 15 }: { look: MachineLook; size?: number }) {
  return (
    <svg className="machine-icon" data-look={look} viewBox="0 0 13 12" width={size} height={(size * 12) / 13} aria-hidden="true">
      {look === 'arch' ? (
        <path transform="translate(.5) scale(.5)" strokeWidth={2} d={arch} />
      ) : (
        <path transform="translate(1.05 .55) scale(.455)" strokeWidth={2.2} strokeLinejoin="round" d={apple} />
      )}
    </svg>
  )
}
