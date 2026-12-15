import { msg } from "@/lib/i18n";
import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from "react";
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent,
  AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog";

type Prompt = { title: string; description: string; action: string };
type Ask = (prompt: Prompt) => Promise<boolean>;
const ConfirmContext = createContext<Ask | null>(null);

export function useConfirm() {
  const ask = useContext(ConfirmContext);
  if (!ask) throw new Error("Missing ConfirmProvider");
  return ask;
}

export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [prompt, setPrompt] = useState<Prompt | null>(null);
  const pending = useRef<((ok: boolean) => void) | null>(null);
  const ask = useCallback<Ask>(next => new Promise(resolve => {
    if (pending.current) return resolve(false);
    pending.current = resolve;
    setPrompt(next);
  }), []);
  function finish(ok: boolean) {
    pending.current?.(ok);
    pending.current = null;
    setPrompt(null);
  }
  return <ConfirmContext.Provider value={ask}>
    {children}
    <AlertDialog open={!!prompt} onOpenChange={open => { if (!open) finish(false); }}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{prompt?.title}</AlertDialogTitle>
          <AlertDialogDescription>{prompt?.description}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{msg("取消")}</AlertDialogCancel>
          <AlertDialogAction variant="destructive" onClick={() => finish(true)}>{prompt?.action}</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </ConfirmContext.Provider>;
}
