import moment from 'moment'

interface DateFieldProps {
  date: string | null
  format?: string
}

export default function DateField({ date, format = 'DD MMM YYYY HH:mm' }: DateFieldProps) {
  if (!date) {
    return <span className="text-sm text-muted-foreground tabular-nums">—</span>
  }

  return (
    <time dateTime={date} className="text-sm text-muted-foreground tabular-nums">
      {moment(date).format(format)}
    </time>
  )
}
