import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";

vi.hoisted(() => {
  (globalThis as typeof globalThis & { __APP_VERSION__: string }).__APP_VERSION__ = "test";
});

import { lazyDialog } from "@/components/lazyDialog";
import { ToastProvider } from "@/components/ui/toast";
import "@/i18n";

type ExampleProps = { name: string; onClose: () => void };

const ExampleDialog = ({ name }: ExampleProps) => <div role="dialog">{name}</div>;

/** What the dialog's first render shows, before any effect runs. */
function firstRender({ Dialog }: ReturnType<typeof lazyDialog<ExampleProps>>) {
  const markup = renderToStaticMarkup(
    <ToastProvider>
      <Dialog name="Example" onClose={() => undefined} />
    </ToastProvider>,
  );
  return markup.includes('<div role="dialog">Example</div>');
}

describe("lazyDialog", () => {
  it("shows the dialog on the first render once its chunk is preloaded", async () => {
    const load = vi.fn(async () => ExampleDialog);
    const dialog = lazyDialog<ExampleProps>(load, ({ onClose }) => onClose());
    expect(firstRender(dialog)).toBe(false);
    expect(load).not.toHaveBeenCalled();

    dialog.preload();
    dialog.preload();
    await vi.waitFor(() => expect(firstRender(dialog)).toBe(true));
    expect(load).toHaveBeenCalledTimes(1);
  });

  it("loads the chunk again after a failed preload", async () => {
    const load = vi.fn(async () => ExampleDialog);
    load.mockRejectedValueOnce(new Error("Failed to fetch dynamically imported module"));
    const dialog = lazyDialog<ExampleProps>(load, ({ onClose }) => onClose());

    dialog.preload();
    await Promise.allSettled(load.mock.results.map((result) => result.value as Promise<unknown>));
    expect(firstRender(dialog)).toBe(false);

    dialog.preload();
    await vi.waitFor(() => expect(firstRender(dialog)).toBe(true));
    expect(load).toHaveBeenCalledTimes(2);
  });
});
