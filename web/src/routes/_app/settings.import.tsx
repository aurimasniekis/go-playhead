import { createFileRoute } from '@tanstack/react-router'
import { ImportPage } from '@/features/imports/ImportPage'

export const Route = createFileRoute('/_app/settings/import')({ component: ImportPage })
