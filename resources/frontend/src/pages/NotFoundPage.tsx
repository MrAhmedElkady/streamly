import { Link } from 'react-router'
import { Page, PageHeader } from '@/components/PageHeader'
import { Button } from '@/components/ui/button'

export function NotFoundPage() {
  return (
    <>
      <PageHeader title="Page not found" description="This address doesn't match any page in Streamly." />
      <Page>
        <Button asChild variant="outline"><Link to="/">Go to overview</Link></Button>
      </Page>
    </>
  )
}
