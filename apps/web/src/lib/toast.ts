import { ref } from "vue";

export interface Toast {
  id: number;
  text: string;
  kind: "info" | "error";
}

const toasts = ref<Toast[]>([]);
let seq = 0;

/** Fila global de avisos rápidos. */
export function useToast() {
  function show(text: string, kind: Toast["kind"] = "info", ms = 4000) {
    const id = ++seq;
    toasts.value.push({ id, text, kind });
    setTimeout(() => dismiss(id), ms);
  }
  function dismiss(id: number) {
    toasts.value = toasts.value.filter((t) => t.id !== id);
  }
  return { toasts, show, dismiss };
}
