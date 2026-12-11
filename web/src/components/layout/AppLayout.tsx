import { Outlet } from 'react-router-dom'
import { Sidebar } from './Sidebar'
import { Topbar } from './Topbar'
import { NoIndex } from '../Seo'

export function AppLayout() {
  return (
    <div className="flex h-screen flex-col">
      {/* Every authenticated app page is private — keep it all out of search. */}
      <NoIndex />
      <Topbar />
      <div className="flex flex-1 overflow-hidden">
        <Sidebar />
        <main className="flex-1 overflow-y-auto">
          {/* max-width keeps tables from sprawling on ultra-wide screens */}
          <div className="mx-auto w-full max-w-[1400px] px-6 py-5">
            <Outlet />
          </div>
        </main>
      </div>
    </div>
  )
}
