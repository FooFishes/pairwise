import { Toaster as Sonner, type ToasterProps } from "sonner"
import { CircleCheckIcon, InfoIcon, OctagonXIcon, TriangleAlertIcon } from "lucide-react"

const Toaster = ({ ...props }: ToasterProps) => {
  return (
    <Sonner
      theme="system"
      className="toaster group"
      icons={{
        success: <CircleCheckIcon className="size-[18px] text-confirmed" />,
        info: <InfoIcon className="size-[18px] text-primary" />,
        warning: <TriangleAlertIcon className="size-[18px] text-pending" />,
        error: <OctagonXIcon className="size-[18px] text-destructive" />,
      }}
      toastOptions={{
        unstyled: true,
        classNames: {
          toast:
            "material flex w-[var(--width)] items-center gap-2.5 rounded-2xl px-4 py-3 text-[14px] text-foreground shadow-[0_0_0_0.5px_rgb(0_0_0/0.06),0_8px_30px_rgb(0_0_0/0.14)]",
          title: "font-semibold",
          description: "text-[13px] text-muted-foreground",
          actionButton:
            "ml-auto shrink-0 rounded-full bg-primary px-3 py-1 text-[13px] font-semibold text-primary-foreground transition-opacity hover:opacity-90",
        },
      }}
      {...props}
    />
  )
}

export { Toaster }
