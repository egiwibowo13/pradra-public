import { Link } from 'react-router-dom'
import { Wordmark } from '@/components/Logo'
import { Markdown } from '../../components/docs/Markdown'
import { Seo } from '../../components/Seo'
import { absoluteUrl, SITE_URL } from '../../lib/seo'

// Effective date is baked at build time so the published document shows a
// stable "last updated" rather than today's render date.
const EFFECTIVE_DATE = '19 July 2026'

const TERMS_MD = `# Terms and Conditions

**Last updated: ${EFFECTIVE_DATE}**

These Terms and Conditions ("Terms") govern your access to and use of
**Pradra Studio**, the AI Solution Lifecycle Platform operated by **Pradra**
("Pradra", "we", "us", or "our"). By creating an account, accessing, or using
the platform (the "Service"), you agree to be bound by these Terms. If you do
not agree, do not use the Service.

## 1. Definitions

- **Service** — the Pradra Studio platform, including its web application,
  APIs, SDKs, CLI, and documentation.
- **Account** — a registered user identity used to access the Service.
- **Organization** — the top-level tenant that owns workspaces, members,
  and quotas.
- **Content** — datasets, models, prompts, configurations, and any other data
  you upload, generate, or process through the Service.

## 2. Eligibility and Accounts

You must be at least 18 years old and able to form a binding contract to use
the Service. You are responsible for:

- providing accurate registration information and keeping it current;
- safeguarding your credentials and API tokens; and
- all activity that occurs under your Account and Organization.

Notify us promptly of any unauthorized use. We may suspend or terminate
Accounts that violate these Terms.

## 3. Plans and Limits

The Service is offered under plans with defined entitlements and resource
limits. Exceeding a plan's entitlements may block further resource creation, and
plan limits may change with reasonable prior notice.

## 4. Acceptable Use

You agree not to:

- use the Service to build, train, or deploy models for unlawful, harmful, or
  infringing purposes;
- upload Content you do not have the right to use;
- attempt to breach, probe, or circumvent security or tenant isolation;
- reverse engineer, resell, or provide the Service to third parties except as
  permitted; or
- overload, disrupt, or interfere with the platform or other tenants.

## 5. Your Content and Data

You retain all rights to your Content. You grant us a limited license to host,
process, and transmit your Content solely to operate and improve the Service
for you. You are responsible for the legality of your Content and for obtaining
any consents required to process it. We handle personal data as described in
our Privacy Policy.

## 6. AI Outputs

The Service may generate predictions, text, embeddings, and other outputs.
Outputs may be inaccurate or incomplete and must not be relied upon as
professional advice. You are responsible for evaluating outputs before acting
on them and for complying with any laws applicable to your use case.

## 7. Intellectual Property

The Service, including its software, design, and documentation, is owned by
Pradra and protected by intellectual property laws. These Terms grant you no
rights to our trademarks or branding except as needed to use the Service.

## 8. Service Availability

We aim for high availability but do not guarantee uninterrupted access.
Features may change, and we may perform maintenance, impose limits, or
deprecate functionality with reasonable notice where practicable.

## 9. Termination

You may stop using the Service at any time. We may suspend or terminate access
for breach of these Terms or to comply with law. On termination,
your right to use the Service ends; we may delete Content after a reasonable
retention period.

## 10. Disclaimers

THE SERVICE IS PROVIDED "AS IS" AND "AS AVAILABLE" WITHOUT WARRANTIES OF ANY
KIND, EXPRESS OR IMPLIED, INCLUDING MERCHANTABILITY, FITNESS FOR A PARTICULAR
PURPOSE, AND NON-INFRINGEMENT.

## 11. Limitation of Liability

TO THE MAXIMUM EXTENT PERMITTED BY LAW, PRADRA WILL NOT BE LIABLE FOR ANY
INDIRECT, INCIDENTAL, SPECIAL, CONSEQUENTIAL, OR PUNITIVE DAMAGES, OR FOR LOST
PROFITS OR DATA. OUR TOTAL LIABILITY FOR ANY CLAIM WILL NOT EXCEED THE AMOUNTS
YOU PAID FOR THE SERVICE IN THE 12 MONTHS BEFORE THE CLAIM.

## 12. Changes to These Terms

We may update these Terms from time to time. Material changes will be
communicated through the Service or by email. Continued use after changes take
effect constitutes acceptance.

## 13. Governing Law

These Terms are governed by the laws of the Republic of Indonesia, without
regard to conflict-of-laws rules. Disputes will be subject to the exclusive
jurisdiction of the courts located in Indonesia.

## 14. Contact

Questions about these Terms? Contact us at **admin@pradra.com**.
`

export function TermsPage() {
  return (
    <div className="bg-background text-foreground flex min-h-screen flex-col">
      <Seo
        title="Terms and Conditions"
        description="The Terms and Conditions governing use of Pradra Studio, the AI Solution Lifecycle Platform by Pradra."
        path="/terms"
        type="article"
        jsonLd={{
          '@context': 'https://schema.org',
          '@type': 'WebPage',
          name: 'Terms and Conditions',
          url: absoluteUrl('/terms'),
          isPartOf: { '@type': 'WebSite', name: 'Pradra Studio', url: SITE_URL },
        }}
      />

      <header className="border-border border-b">
        <div className="mx-auto flex max-w-3xl items-center justify-between px-5 py-4">
          <Link to="/" aria-label="Pradra Studio home">
            <Wordmark textClassName="text-sm" iconClassName="h-5 w-5" />
          </Link>
          <nav className="text-muted-foreground flex items-center gap-5 text-sm">
            <Link to="/docs" className="hover:text-foreground transition-colors">
              Docs
            </Link>
            <Link to="/login" className="hover:text-foreground transition-colors">
              Sign in
            </Link>
          </nav>
        </div>
      </header>

      <main className="mx-auto w-full max-w-3xl flex-1 px-5 py-10">
        <Markdown content={TERMS_MD} />
      </main>

      <footer className="border-border border-t">
        <div className="text-muted-foreground mx-auto flex max-w-3xl items-center justify-between px-5 py-6 text-xs">
          <span>© {new Date().getFullYear()} Pradra</span>
          <Link to="/" className="hover:text-foreground transition-colors">
            Back to home
          </Link>
        </div>
      </footer>
    </div>
  )
}
