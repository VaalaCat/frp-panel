'use client'

import {
  ColumnDef,
  flexRender,
  getSortedRowModel,
  getCoreRowModel,
  ColumnFiltersState,
  useReactTable,
  getFilteredRowModel,
  getPaginationRowModel,
  SortingState,
  Table as TableType,
  Row,
} from '@tanstack/react-table'

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

import React from 'react'
import { Input } from '@/components/ui/input'
import { DataTablePagination } from './data_table_pagination'
import { useTranslation } from 'react-i18next'

interface DataTableProps<TData, TValue> {
  columns: ColumnDef<TData, TValue>[]
  data?: TData[]
  filterColumnName?: string
  table: TableType<TData>
  toolbar?: React.ReactNode
  // 可选:渲染展开行的详情内容(需要 table 自行配置 getExpandedRowModel/getRowCanExpand)。
  // 不传时行为与之前完全一致,现有 4 个调用方(network-list/wireguard-list/
  // wireguard-link-list/endpoint-list)均无需改动。
  renderExpandedRow?: (row: Row<TData>) => React.ReactNode
}

export function DataTable<TData, TValue>({ columns, filterColumnName, table, toolbar, renderExpandedRow }: DataTableProps<TData, TValue>) {
  const { t } = useTranslation()

  return (
    <div className="space-y-4">
      {(toolbar || filterColumnName) && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          {filterColumnName ? (
            <Input
              placeholder={t('table.filter.placeholder', { column: filterColumnName })}
              value={(table.getColumn(filterColumnName)?.getFilterValue() as string) ?? ''}
              onChange={(event) => table.getColumn(filterColumnName)?.setFilterValue(event.target.value)}
              className="max-w-sm"
            />
          ) : null}
          {toolbar && <div className="flex items-center gap-2">{toolbar}</div>}
        </div>
      )}
      <div className="rounded-md border">
        <Table>
          <TableHeader>
            {table.getHeaderGroups().map((headerGroup) => (
              <TableRow key={headerGroup.id} className='text-nowrap'>
                {headerGroup.headers.map((header) => {
                  return (
                    <TableHead key={header.id}>
                      {header.isPlaceholder ? null : flexRender(header.column.columnDef.header, header.getContext())}
                    </TableHead>
                  )
                })}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {table.getRowModel().rows?.length ? (
              table.getRowModel().rows.map((row) => (
                <React.Fragment key={row.id}>
                  <TableRow data-state={row.getIsSelected() && 'selected'}>
                    {row.getVisibleCells().map((cell) => (
                      <TableCell key={cell.id}>{flexRender(cell.column.columnDef.cell, cell.getContext())}</TableCell>
                    ))}
                  </TableRow>
                  {renderExpandedRow && row.getIsExpanded() && (
                    <TableRow data-state="expanded">
                      <TableCell colSpan={row.getVisibleCells().length} className="bg-muted/30 p-4">
                        {renderExpandedRow(row)}
                      </TableCell>
                    </TableRow>
                  )}
                </React.Fragment>
              ))
            ) : (
              <TableRow>
                <TableCell colSpan={columns.length} className="h-24 text-center">
                  {t('table.noData')}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
      <div className="my-2">
        <DataTablePagination table={table} />
      </div>
    </div>
  )
}
