import { act, renderHook } from "@testing-library/react";
import { useScrollFade } from "@/app/hooks/useScrollFade";

function attachScrollable(el: HTMLDivElement | null) {
  if (!el) return;
  Object.defineProperty(el, "scrollHeight", { value: 500, configurable: true });
  Object.defineProperty(el, "clientHeight", { value: 100, configurable: true });
}

describe("useScrollFade", () => {
  it("updates when a section grows inside a fixed-height editor", () => {
    const observe = jest.spyOn(ResizeObserver.prototype, "observe");
    const Observer = window.ResizeObserver;
    const resize = jest
      .spyOn(window, "ResizeObserver")
      .mockImplementation((callback) => new Observer(callback));
    try {
      const { result, rerender } = renderHook(
        (active: boolean) => useScrollFade(active),
        { initialProps: false }
      );
      const editor = document.createElement("div");
      const section = document.createElement("div");
      editor.append(section);
      result.current.scrollRef.current = editor;
      rerender(true);
      expect(observe).toHaveBeenCalledWith(section);
      expect(result.current.showBottomFade).toBe(false);
      attachScrollable(editor);
      const [update] = resize.mock.calls[0];
      act(() => update([], resize.mock.instances[0]));
      expect(result.current.showBottomFade).toBe(true);
    } finally {
      resize.mockRestore();
      observe.mockRestore();
    }
  });

  it("clears fades when it goes inactive", () => {
    const { result, rerender } = renderHook(
      ({ active }) => useScrollFade(active),
      { initialProps: { active: false } }
    );

    act(() => {
      const el = document.createElement("div");
      attachScrollable(el);
      result.current.scrollRef.current = el;
    });
    rerender({ active: true });
    expect(result.current.showBottomFade).toBe(true);

    rerender({ active: false });
    expect(result.current.showBottomFade).toBe(false);
    expect(result.current.showTopFade).toBe(false);
  });
});
