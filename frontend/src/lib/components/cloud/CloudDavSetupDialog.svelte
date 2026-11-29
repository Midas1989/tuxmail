<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- Dialog around CloudDavSetup (Files screen, Settings > Kalender & Kontakte). -->
<script lang="ts">
  import { cloud } from '../../state';
  import { t } from '../../i18n/index.svelte';
  import type { CloudAccount } from '../../types';
  import Modal from '../common/Modal.svelte';
  import CloudDavSetup from './CloudDavSetup.svelte';

  interface Props {
    account: CloudAccount;
    onclose: (created: boolean) => void;
  }
  let { account, onclose }: Props = $props();
</script>

<Modal title={t('cloud.connect.davSetup.title')} onclose={() => onclose(false)} width="520px">
  <CloudDavSetup
    {account}
    ondone={(created) => {
      if (created) void cloud.load();
      onclose(created);
    }}
  />
</Modal>
