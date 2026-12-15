import { type ReactNode } from "react";
import { ChevronRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";

export function Disclosure({ title, children, defaultOpen, className }: {
  title: ReactNode; children: ReactNode; defaultOpen?: boolean; className?: string;
}) {
  return <Collapsible defaultOpen={defaultOpen} className={className}>
    <CollapsibleTrigger asChild>
      <Button type="button" variant="ghost" size="sm" className="group/disclosure h-auto min-h-8 w-full min-w-0 justify-start gap-2 px-2 py-1.5 text-left text-xs">
        <ChevronRight className="transition-transform group-data-[state=open]/disclosure:rotate-90" />{title}
      </Button>
    </CollapsibleTrigger>
    <CollapsibleContent>{children}</CollapsibleContent>
  </Collapsible>;
}
