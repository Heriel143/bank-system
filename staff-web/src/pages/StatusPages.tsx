import { Button, Result } from 'antd'
import { Link } from 'react-router'

/** Forbidden is a page shown to a role it isn't for. */
export function Forbidden() {
  return (
    <Result
      status="403"
      title="Not for your role"
      subTitle="This page is for other members of staff."
      extra={
        <Link to="/">
          <Button type="primary">Back to the dashboard</Button>
        </Link>
      }
    />
  )
}

export function NotFound() {
  return (
    <Result
      status="404"
      title="Page not found"
      extra={
        <Link to="/">
          <Button type="primary">Dashboard</Button>
        </Link>
      }
    />
  )
}
