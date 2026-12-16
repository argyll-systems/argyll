import { render, screen } from "@testing-library/react";
import { t } from "@/app/testUtils/i18n";
import CodePreview, { previewLines } from "./CodePreview";

describe("CodePreview", () => {
  test("shows short code in full", () => {
    render(<CodePreview title="Code" code={"a\nb"} />);

    expect(screen.getByText("Code:")).toBeInTheDocument();
    expect(screen.getByText(/a\s+b/)).toBeInTheDocument();
    expect(
      screen.queryByText(t("codePreview.moreLines", { count: 0 }))
    ).not.toBeInTheDocument();
  });

  test("cuts long code after ten lines", () => {
    const code = Array.from({ length: 12 }, (_, i) => `line${i}`).join("\n");
    render(<CodePreview title="Code" code={code} />);

    expect(screen.getByText(/line9/)).toBeInTheDocument();
    expect(screen.queryByText(/line10/)).not.toBeInTheDocument();
    expect(
      screen.getByText(t("codePreview.moreLines", { count: 2 }))
    ).toBeInTheDocument();
  });

  describe("previewLines", () => {
    it("returns preview with first N lines", () => {
      const code = "line1\nline2\nline3\nline4\nline5\nline6";
      const result = previewLines(code, 3);
      expect(result.preview).toBe("line1\nline2\nline3");
      expect(result.lineCount).toBe(6);
    });

    it("handles code shorter than maxLines", () => {
      const code = "line1\nline2";
      const result = previewLines(code, 5);
      expect(result.preview).toBe("line1\nline2");
      expect(result.lineCount).toBe(2);
    });

    it("handles single line code", () => {
      const code = "single line";
      const result = previewLines(code, 5);
      expect(result.preview).toBe("single line");
      expect(result.lineCount).toBe(1);
    });

    it("handles empty code", () => {
      const code = "";
      const result = previewLines(code, 5);
      expect(result.preview).toBe("");
      expect(result.lineCount).toBe(1);
    });

    it("keeps a leading return, which the tooltip shows as written", () => {
      const code = "return x > 10";
      const result = previewLines(code, 5);
      expect(result.preview).toBe("return x > 10");
      expect(result.lineCount).toBe(1);
    });
  });
});
