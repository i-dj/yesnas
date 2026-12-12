import { ICON } from '../../components/icons'
import { Button, Callout } from '../../components/ui'
import { copyText } from '../../lib/copy'
import { t } from '../../lib/i18n'

/** Prompt when the root component needs to be installed or updated; not shown when normal */
export const Setup = ({ command }: { command: string }) =>
  command && (
    <Callout
      tone="warn"
      title={t`The system helper needs an update`}
      action={
        <Button size="sm" icon={ICON.copy} onClick={() => void copyText(command, t`Command copied`)}>
          {t`Copy command`}
        </Button>
      }
    >
      {t`Run this once in your computer's terminal and enter the server password: `}
      <span className="font-mono break-all">{command}</span>
    </Callout>
  )
