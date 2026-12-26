import { useState, type CSSProperties, type ReactNode } from "react";
import { cn } from "../lib/utils";
import { Button } from "./ui/button";
import { Skeleton } from "./ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "./ui/table";

/** A column: a heading, and what each row shows in it. */
export interface Column<T> {
  key?: string;
  title: ReactNode;
  /** Shown as a cell. Without it, the row's field `dataIndex` is shown. */
  render?: (row: T, index: number) => ReactNode;
  dataIndex?: keyof T;
  align?: "left" | "right" | "center";
  width?: CSSProperties["width"];
  /** Lets long text wrap, instead of keeping the cell on one line. */
  wrap?: boolean;
  className?: string;
}

/**
 * DataTable is a table of rows in the Sand look: lines between rows, muted
 * headings, a horizontal scroll on a narrow screen, loading rows, and a line
 * when there's nothing to show.
 */
export function DataTable<T>({
  rows,
  columns,
  rowKey,
  loading,
  empty = "Nothing here yet.",
  rowClassName,
  caption,
  pageSize,
}: {
  rows: readonly T[];
  columns: Column<T>[];
  rowKey: keyof T | ((row: T) => string);
  loading?: boolean;
  empty?: ReactNode;
  rowClassName?: (row: T) => string | undefined;
  /** Read out by screen readers: what the table holds. */
  caption?: string;
  /** Shows this many rows a page, with Previous and Next, when there are more. */
  pageSize?: number;
}) {
  const [page, setPage] = useState(0);
  const pages = pageSize ? Math.max(1, Math.ceil(rows.length / pageSize)) : 1;
  const current = Math.min(page, pages - 1);
  const shown = pageSize
    ? rows.slice(current * pageSize, (current + 1) * pageSize)
    : rows;
  const keyOf = (row: T) =>
    typeof rowKey === "function" ? rowKey(row) : String(row[rowKey]);
  const alignClass = (a?: Column<T>["align"]) =>
    a === "right" ? "text-right" : a === "center" ? "text-center" : undefined;

  return (
    <div>
      <Table>
        {caption && <caption className="sr-only">{caption}</caption>}
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            {columns.map((c, i) => (
              <TableHead
                key={c.key ?? i}
                style={{ width: c.width }}
                className={cn(
                  "text-xs font-semibold text-muted-foreground",
                  alignClass(c.align),
                )}
              >
                {c.title === "" ? (
                  <span className="sr-only">Actions</span>
                ) : (
                  c.title
                )}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {loading && rows.length === 0
            ? [0, 1, 2].map((i) => (
                <TableRow key={`loading-${i}`} className="hover:bg-transparent">
                  <TableCell colSpan={columns.length}>
                    <Skeleton className="h-6 w-full" />
                  </TableCell>
                </TableRow>
              ))
            : rows.length === 0 && (
                <TableRow className="hover:bg-transparent">
                  <TableCell
                    colSpan={columns.length}
                    className="py-10 text-center whitespace-normal text-muted-foreground"
                  >
                    {empty}
                  </TableCell>
                </TableRow>
              )}
          {shown.map((row, i) => (
            <TableRow key={keyOf(row)} className={rowClassName?.(row)}>
              {columns.map((c, j) => (
                <TableCell
                  key={c.key ?? j}
                  className={cn(
                    "py-3",
                    alignClass(c.align),
                    c.wrap && "whitespace-normal",
                    c.className,
                  )}
                >
                  {c.render
                    ? c.render(row, i)
                    : c.dataIndex !== undefined
                      ? (row[c.dataIndex] as ReactNode)
                      : null}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {pages > 1 && (
        <div className="mt-3 flex items-center justify-end gap-2 text-[13px] text-muted-foreground">
          <span>
            Page {current + 1} of {pages}
          </span>
          <Button
            variant="outline"
            size="sm"
            disabled={current === 0}
            onClick={() => setPage(current - 1)}
          >
            Previous
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={current >= pages - 1}
            onClick={() => setPage(current + 1)}
          >
            Next
          </Button>
        </div>
      )}
    </div>
  );
}
