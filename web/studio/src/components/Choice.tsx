import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

export function Choice({ value, onChange, options, label, id, className, disabled }: {
  value: string; onChange: (value: string) => void; options: { value: string; label: string }[];
  label: string; id?: string; className?: string; disabled?: boolean;
}) {
  // Radix reserves the empty string for clearing a selection.
  return <Select disabled={disabled} value={"v:" + value} onValueChange={next => onChange(next.slice(2))}>
    <SelectTrigger id={id} aria-label={label} className={className ?? "w-full"}><SelectValue /></SelectTrigger>
    <SelectContent>{options.map(option => <SelectItem key={option.value} value={"v:" + option.value}>{option.label}</SelectItem>)}</SelectContent>
  </Select>;
}
