import { ToggleGroup, ToggleGroupItem } from './ui/toggle-group'

/** Segments picks one of a few views: the pill row from the mock-up. */
export function Segments<V extends string>({
  label,
  value,
  onChange,
  options,
}: {
  label: string
  value: V
  onChange: (v: V) => void
  options: { value: V; label: string }[]
}) {
  return (
    <ToggleGroup
      type="single"
      aria-label={label}
      value={value}
      onValueChange={(v) => v && onChange(v as V)}
      className="w-fit flex-wrap justify-start gap-1 rounded-full bg-card p-1"
    >
      {options.map((o) => (
        <ToggleGroupItem
          key={o.value}
          value={o.value}
          className="rounded-full! px-4 text-[13px] data-[state=on]:bg-primary data-[state=on]:text-primary-foreground"
        >
          {o.label}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  )
}
