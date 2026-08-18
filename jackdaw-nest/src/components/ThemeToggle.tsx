import type { ThemeChoice } from '../hooks/useTheme'

const OPTIONS: { value: ThemeChoice; label: string }[] = [
  { value: 'system', label: 'AUTO' },
  { value: 'light', label: 'DAY' },
  { value: 'dark', label: 'NIGHT' },
]

export function ThemeToggle({ value, onChange }: { value: ThemeChoice; onChange: (choice: ThemeChoice) => void }) {
  return (
    <fieldset className="theme-toggle">
      <legend className="visually-hidden">Color theme</legend>
      {OPTIONS.map((opt) => (
        <label key={opt.value} className="theme-toggle__option">
          <input
            type="radio"
            name="theme"
            value={opt.value}
            checked={value === opt.value}
            onChange={() => onChange(opt.value)}
          />
          <span aria-hidden="true">[{value === opt.value ? '*' : ' '}]</span> {opt.label}
        </label>
      ))}
    </fieldset>
  )
}
