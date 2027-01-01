// Shared by the visible /agents FAQ and its FAQPage JSON-LD.
import type { FaqItem } from './seo';

export const AGENTS_FAQ: FaqItem[] = [
  {
    question: 'Which option should I choose?',
    answer:
      'freehire Assistant works on the site with Pro. MCP connects an assistant you use, such as Claude, ChatGPT, Codex or Grok Build. CLI suits the terminal or a local agent that also needs your files. The read API is free for personal and non-commercial use, and a Jobs API plan licenses the data for your product.',
  },
  {
    question: 'Do I need Pro or an account to get started?',
    answer:
      'The built-in Assistant is part of Pro. CLI job search, employer data and market figures need no account. The hosted MCP asks you to sign in, then can save jobs, update stages and use your profile. Your external assistant may need its own subscription.',
  },
  {
    question: 'How do I connect my account?',
    answer:
      'For MCP, add the server address and approve OAuth in your browser when asked. In Codex, run codex mcp login freehire. In Claude Code, use /mcp. For the CLI, run freehire auth login. The built-in assistant uses your freehire sign-in.',
  },
  {
    question: 'Can my assistant submit applications for me?',
    answer:
      'Yes, with your approval. Connect with OAuth and enable “Let connected agents apply for me” under Account → Integrations → API keys. Ask the assistant to prepare an application on a supported employer form, then review and approve it. This depends on your plan and allowance. Saving a job or marking it applied sends nothing to the employer. The browser extension can also fill a form for you to send.',
  },
  {
    question: 'Does each option use the same tracking board?',
    answer: 'Yes. With the same account, the built-in assistant, MCP and CLI update the board you see on the website.',
  },
];
