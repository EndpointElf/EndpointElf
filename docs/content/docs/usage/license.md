---
weight: 60
seoTitle: EndpointElf License Key
description: Set an EndpointElf license key with ENDPOINTELF_LICENSE_KEY or endpointelf.yaml to use the full CLI feature set.
---

# Getting a License Key

To use EndpointElf's full feature set and fully document your service a license key is required. After purchasing, you’ll receive a unique license key via email, which you can enter in the EndpointElf settings to activate. If you don’t see the email, be sure to check your spam folder or [contact support](mailto:support@endpointelf.com) for assistance.

## Why would I need a license?

A license for EndpointElf gives you access to the full functionality of the tool, ensuring accurate and comprehensive route extraction for your Go projects. Licensed users also benefit from priority support and advanced features that improve workflow efficiency and help you maintain up-to-date OpenAPI documentation.

## Configure License Key

Set the `ENDPOINTELF_LICENSE_KEY` environmental variable or include the key in EndpointElf's yaml config. A filepath is also accepted defined in `ENDPOINTELF_LICENSE_FILE` or in the yaml config.

```yaml
license:
  key: <string>
  filepath: <string>
```

Read the [configuration page](/docs/usage/configuration/) for more details.


## Need Help?

Reach out to the [support team](mailto:support@endpointelf.com) for assistance.
