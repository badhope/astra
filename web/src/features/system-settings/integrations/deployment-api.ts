import { api } from '@/lib/api'

export async function testDeploymentConnectionWithKey(apiKey: string) {
  const res = await api.post<{ success?: boolean; message?: string }>(
    '/api/deployments/test-connection',
    { api_key: apiKey }
  )
  return res.data
}
