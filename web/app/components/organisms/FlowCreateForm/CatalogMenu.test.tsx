import { act, fireEvent, render, screen } from "@testing-library/react";
import { ChatItemType } from "@/app/api";
import { useChatStore } from "@/app/store/chatStore";
import { t } from "@/app/testUtils/i18n";
import CatalogMenu from "./CatalogMenu";

interface MockManagerProps {
  isOpen: boolean;
  onClose: () => void;
  feedId?: string;
  schemaName?: string;
  highlightedIds?: string[];
  highlightedNames?: string[];
}

// A declaration, so jest.mock's hoisted factories can reach it
function mockManager(name: string) {
  const MockManager = ({
    isOpen,
    onClose,
    feedId,
    schemaName,
    highlightedIds,
    highlightedNames,
  }: MockManagerProps) => {
    const at = feedId ?? schemaName;
    const highlighted = highlightedIds ?? highlightedNames;
    return isOpen ? (
      <button onClick={onClose}>
        {name} open{at ? ` at ${at}` : ""}
        {highlighted?.length ? ` with ${highlighted.join(" and ")}` : ""}
      </button>
    ) : null;
  };
  return MockManager;
}

jest.mock("@/app/components/organisms/SpaceManager", () => ({
  __esModule: true,
  default: mockManager("Spaces"),
}));

jest.mock("@/app/components/organisms/FeedManager", () => ({
  __esModule: true,
  default: mockManager("Feeds"),
}));

jest.mock("@/app/components/organisms/SchemaManager", () => ({
  __esModule: true,
  default: mockManager("Schemas"),
}));

const mockSetSpaceId = jest.fn();
jest.mock("@/app/contexts/UIContext", () => ({
  useUI: () => ({ spaceId: "risk", setSpaceId: mockSetSpaceId }),
}));

jest.mock("@/app/store/flowStore", () => ({
  useSpaces: () => [
    { id: "risk", name: "Risk" },
    { id: "sales", name: "Sales" },
  ],
}));

const openMenu = () =>
  fireEvent.click(
    screen.getByRole("button", { name: t("flowCreate.catalogMenu") })
  );

describe("CatalogMenu", () => {
  test("lists the Catalog managers", () => {
    render(<CatalogMenu />);
    expect(screen.queryByRole("menu")).toBeNull();

    openMenu();
    expect(
      screen.getByRole("menuitem", { name: t("spaceManager.title") })
    ).toBeInTheDocument();
    expect(
      screen.getByRole("menuitem", { name: t("feedManager.title") })
    ).toBeInTheDocument();
    expect(
      screen.getByRole("menuitem", { name: t("schemaManager.title") })
    ).toBeInTheDocument();
  });

  test.each([
    ["spaceManager.title", "Spaces open"],
    ["feedManager.title", "Feeds open"],
    ["schemaManager.title", "Schemas open"],
  ])("opens %s and closes it", (labelKey, opened) => {
    render(<CatalogMenu />);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: t(labelKey) }));

    expect(screen.queryByRole("menu")).toBeNull();
    fireEvent.click(screen.getByText(opened));
    expect(screen.queryByText(opened)).toBeNull();
  });

  test("opens a manager from the keyboard", () => {
    render(<CatalogMenu />);
    const button = screen.getByRole("button", {
      name: t("flowCreate.catalogMenu"),
    });
    fireEvent.keyDown(button, { key: "ArrowDown" });
    fireEvent.keyDown(button, { key: "ArrowDown" });
    fireEvent.keyDown(button, { key: "Enter" });

    expect(screen.getByText("Feeds open")).toBeInTheDocument();
  });

  test.each([
    ["spaceManager.title", "Spaces open"],
    ["feedManager.title", "Feeds open"],
  ])("keeps keys typed in %s away from the menu", (labelKey, opened) => {
    render(<CatalogMenu />);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: t(labelKey) }));

    fireEvent.keyDown(screen.getByText(opened), { key: " " });
    fireEvent.keyDown(screen.getByText(opened), { key: "Enter" });
    expect(screen.queryByRole("menu")).toBeNull();
  });

  const show = (type: ChatItemType, ids: string[]) => {
    render(<CatalogMenu />);
    act(() => {
      useChatStore.setState({
        action: { type: "show", items: ids.map((id) => ({ type, id })) },
      });
    });
    expect(useChatStore.getState().action).toBeNull();
  };

  test.each<[ChatItemType, string[], string]>([
    ["feed", ["rates"], "Feeds open at rates"],
    ["feed", ["rates", "fees"], "Feeds open with rates and fees"],
    ["schema", ["amount"], "Schemas open at amount"],
    ["schema", ["amount", "order"], "Schemas open with amount and order"],
    ["space", ["risk", "sales"], "Spaces open with risk and sales"],
  ])("a chat action shows %s %j", (type, ids, opened) => {
    show(type, ids);
    expect(screen.getByText(opened)).toBeInTheDocument();
  });

  test("an arrow key clears highlighted rows", () => {
    show("schema", ["amount", "order"]);
    fireEvent.keyDown(document.body, { key: "ArrowDown" });
    expect(screen.getByText("Schemas open")).toBeInTheDocument();
  });

  test.each([
    ["sales", [["sales"]]],
    ["risk", []],
    ["gone", []],
  ])("a chat action selects Space %s only when it changes", (id, calls) => {
    mockSetSpaceId.mockClear();
    show("space", [id]);
    expect(mockSetSpaceId.mock.calls).toEqual(calls);
  });
});
