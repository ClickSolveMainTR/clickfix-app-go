import type {
  WorkPortalInvitation,
  WorkProjectCustomer,
  WorkProjectCustomerInput,
  WorkProjectCustomerPage,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

/** Largest page the API gives. */
const PAGE = 100;

const header = (slug: string) => ({ "X-Organization": slug });

/** Customers of a project and their invitations (TMS-45). */
export const customersService = {
  /** Every customer and open invitation; the API gives them in pages. */
  list: async (slug: string, uuid: string) => {
    const customers: WorkProjectCustomer[] = [];
    for (;;) {
      const result = await apiClient.GET("/v1/work/projects/{uuid}/customers", {
        params: {
          header: header(slug),
          path: { uuid },
          query: { limit: PAGE, offset: customers.length },
        },
      });
      const page = await unwrap<WorkProjectCustomerPage>(result, {
        silent: true,
      });
      customers.push(...page.items);
      if (!page.items.length || customers.length >= page.total)
        return customers;
    }
  },

  invite: async (
    slug: string,
    uuid: string,
    body: WorkProjectCustomerInput,
  ) => {
    const result = await apiClient.POST("/v1/work/projects/{uuid}/customers", {
      params: { header: header(slug), path: { uuid } },
      body,
    });
    return unwrap<WorkProjectCustomer>(result, { silent: true });
  },

  resend: async (slug: string, uuid: string, customerUuid: string) => {
    const result = await apiClient.POST(
      "/v1/work/projects/{uuid}/customers/{customerUuid}/resend",
      { params: { header: header(slug), path: { uuid, customerUuid } } },
    );
    return unwrap<WorkProjectCustomer>(result);
  },

  remove: async (slug: string, uuid: string, customerUuid: string) => {
    const result = await apiClient.DELETE(
      "/v1/work/projects/{uuid}/customers/{customerUuid}",
      { params: { header: header(slug), path: { uuid, customerUuid } } },
    );
    return unwrap(result);
  },
};

/** The invitation link; public, errors are shown by the page. */
export const portalInvitationService = {
  preview: async (organization: string, token: string) => {
    const result = await apiClient.GET(
      "/v1/work/portal/{organization}/invitations/{token}",
      { params: { path: { organization, token } } },
    );
    return unwrap<WorkPortalInvitation>(result, { silent: true });
  },

  accept: async (organization: string, token: string, name: string) => {
    const result = await apiClient.POST(
      "/v1/work/portal/{organization}/invitations/{token}/accept",
      { params: { path: { organization, token } }, body: { name } },
    );
    return unwrap(result, { silent: true });
  },
};
